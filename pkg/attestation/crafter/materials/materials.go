//
// Copyright 2024-2026 The Chainloop Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package materials

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"buf.build/go/protovalidate"
	"code.cloudfoundry.org/bytefmt"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/google/go-containerregistry/pkg/authn"
	cr_v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	AnnotationToolNameKey    = "chainloop.material.tool.name"
	AnnotationToolVersionKey = "chainloop.material.tool.version"
	AnnotationToolsKey       = "chainloop.material.tools"
	AnnotationMaterialSize   = "chainloop.material.size"
	// AnnotationMaterialReferences links a material to one or more other
	// materials in the same attestation by their name (comma-separated).
	// Modeled on the OCI referrers API: the edge is stored on the referrer
	// (e.g. the EVIDENCE file) pointing at its subject(s); the reverse
	// direction is resolved by lookup. Generic across material kinds.
	AnnotationMaterialReferences = "chainloop.material.references"
	// AnnotationPolicyInput records, on an EVIDENCE material sourced via
	// --policy-input-from-file, the name of the policy input the file fed
	// (e.g. "ignored_paths"). The material name cannot carry it because input
	// names may contain underscores, which material names disallow.
	AnnotationPolicyInput = "chainloop.material.policy_input"
	// AnnotationScanTypesKey records, on a multi-engine scan material, the
	// distinct scan types present in the report (sorted, comma-joined; e.g.
	// "iac,sast,sca"). It lets attestation-level policies that match purely by
	// annotation (e.g. the *-scan-present compliance policies) tell which kinds of
	// analysis actually ran without reading material content. Values are drawn
	// from the canonical ScanType* vocabulary below, not from any single vendor's
	// engine names, so the annotation stays consistent across material kinds.
	AnnotationScanTypesKey = "chainloop.material.scan.types"
)

// Canonical scan types for the AnnotationScanTypesKey annotation. A material
// crafter that inspects a multi-engine report must normalize each vendor's
// engine identifiers onto this generic vocabulary rather than emitting the raw
// names, keeping the annotation meaningful across material kinds.
const (
	ScanTypeSAST        = "sast"         // Static Application Security Testing
	ScanTypeSCA         = "sca"          // Software Composition Analysis
	ScanTypeIaC         = "iac"          // Infrastructure as Code scanning
	ScanTypeContainer   = "container"    // Container image scanning
	ScanTypeSupplyChain = "supply-chain" // Supply-chain security scanning
	ScanTypeSecrets     = "secrets"      // Secret detection
)

// IsLegacyAnnotation returns true if the annotation key is a legacy annotation
func IsLegacyAnnotation(key string) bool {
	return key == AnnotationToolNameKey || key == AnnotationToolVersionKey
}

// AppendReferences returns the value for the chainloop.material.references
// annotation with names appended to the existing comma-separated list,
// preserving any existing entries and skipping duplicates. It is the shared
// primitive behind every material cross-link so the append semantics stay
// consistent regardless of the caller.
func AppendReferences(existing string, names ...string) string {
	var refs []string
	if existing != "" {
		refs = strings.Split(existing, ",")
	}
	seen := make(map[string]struct{}, len(refs))
	for _, r := range refs {
		seen[r] = struct{}{}
	}
	for _, n := range names {
		if _, ok := seen[n]; !ok {
			refs = append(refs, n)
			seen[n] = struct{}{}
		}
	}
	return strings.Join(refs, ",")
}

// Tool represents a tool with name and version
type Tool struct {
	Name    string
	Version string
}

// SetToolsAnnotation sets the tools annotation as a JSON array in "name@version" format
func SetToolsAnnotation(m *api.Attestation_Material, tools []Tool) {
	if len(tools) == 0 {
		return
	}

	// Build array of "name@version" strings
	toolStrings := make([]string, 0, len(tools))
	for _, tool := range tools {
		toolStr := tool.Name
		if tool.Version != "" {
			toolStr = fmt.Sprintf("%s@%s", tool.Name, tool.Version)
		}
		toolStrings = append(toolStrings, toolStr)
	}

	// Marshal to JSON array
	if toolsJSON, err := json.Marshal(toolStrings); err == nil {
		m.Annotations[AnnotationToolsKey] = string(toolsJSON)
	}
}

var (
	// ErrInvalidMaterialType is returned when the provided material type
	// is not from the kind we are expecting
	ErrInvalidMaterialType = fmt.Errorf("unexpected material type")
	// ErrBaseUploadAndCraft is returned as a base error when the upload and craft of a material fails
	ErrBaseUploadAndCraft = errors.New("upload and craft error")
)

// setMainComponent sets the main component information on an SBOM material.
// Shared by CycloneDX and SPDX crafters.
func setMainComponent(m *api.Attestation_Material, name, kind, version string) {
	m.M.(*api.Attestation_Material_SbomArtifact).SbomArtifact.MainComponent =
		&api.Attestation_Material_SBOMArtifact_MainComponent{
			Name: name, Kind: kind, Version: version,
		}
}

type crafterCommon struct {
	logger *zerolog.Logger
	input  *schemaapi.CraftingSchema_Material
}

// uploadAndCraftOpts tunes uploadAndCraft behaviour.
type uploadAndCraftOpts struct {
	// emptyContentFallback, when set, replaces the artifact content if the file
	// on disk is empty (zero bytes). Report types that are legitimately empty
	// (e.g. a TruffleHog scan that finds no secrets emits no output) use this to
	// craft a canonical representation ("[]") instead of a zero-byte file. This
	// keeps the recorded digest meaningful and avoids the universal empty-file
	// digest, which would collide across unrelated empty materials of any type.
	// The original filename is preserved.
	emptyContentFallback []byte

	// contentOverride, when set, is stored and uploaded instead of the bytes on
	// disk. It exists for crafters that must transform an artifact before it
	// leaves the machine, such as redacting secrets out of an AI coding session.
	// The recorded digest, size and uploaded (or inline) body then all describe
	// the transformed content, which is the only content that ever reaches the
	// CAS. The file on disk is left untouched, but it is no longer what the
	// material describes: such a crafter must also report the transformed bytes
	// (see transformCrafter), since reading the artifact back off disk would no
	// longer yield the stored content. The original filename is preserved.
	contentOverride []byte
}

type uploadAndCraftOption func(*uploadAndCraftOpts)

// withEmptyContentFallback substitutes canonical content when the artifact file
// is empty, rather than rejecting it.
func withEmptyContentFallback(content []byte) uploadAndCraftOption {
	return func(o *uploadAndCraftOpts) { o.emptyContentFallback = content }
}

// withContentOverride stores and uploads the given bytes instead of the file on
// disk, preserving the artifact's filename.
func withContentOverride(content []byte) uploadAndCraftOption {
	return func(o *uploadAndCraftOpts) { o.contentOverride = content }
}

// uploadAndCraft uploads the artifact to CAS and crafts the material
// this function is used by all the uploadable artifacts crafters (SBOMs, JUnit, and more in the future)
func uploadAndCraft(ctx context.Context, input *schemaapi.CraftingSchema_Material, backend *casclient.CASBackend, artifactPath string, l *zerolog.Logger, opts ...uploadAndCraftOption) (*api.Attestation_Material, error) {
	options := &uploadAndCraftOpts{}
	for _, o := range opts {
		o(options)
	}

	// 1 - Resolve the content to store and check it fits the provided CAS backend
	result, err := resolveContent(artifactPath, options.contentOverride)
	if err != nil {
		return nil, fmt.Errorf("getting file stats: %w", err)
	}
	defer func() { _ = result.r.Close() }()

	if result.size == 0 {
		if len(options.emptyContentFallback) == 0 {
			return nil, fmt.Errorf("%w: %w", ErrBaseUploadAndCraft, errors.New("file is empty"))
		}
		// Substitute canonical content for the empty file, preserving the
		// original filename, so the digest reflects the report's meaning.
		_ = result.r.Close()
		result, err = fileStatsFromBytes(result.filename, options.emptyContentFallback)
		if err != nil {
			return nil, fmt.Errorf("getting file stats: %w", err)
		}
	}

	// Determine if we should skip the upload based on contract setting
	shouldSkipUpload := input.SkipUpload

	l.Debug().Str("filename", result.filename).Str("digest", result.digest).Str("path", artifactPath).
		Str("size", bytefmt.ByteSize(uint64(result.size))).
		Str("max_size", bytefmt.ByteSize(uint64(backend.MaxSize))).
		Str("backend", backend.Name).Bool("skip_upload", shouldSkipUpload).
		Bool("content_override", options.contentOverride != nil).Msg("crafting file")

	// If there is a max size set and the file is bigger than that, return an error
	// Only check size if we're actually going to upload (not skipped)
	if !shouldSkipUpload && backend.MaxSize > 0 && result.size > backend.MaxSize {
		return nil, fmt.Errorf("%w: %w", ErrBaseUploadAndCraft, fmt.Errorf("this file is too big for the %s CAS backend, please contact your administrator: fileSize=%s, maxSize=%s", backend.Name, bytefmt.ByteSize(uint64(result.size)), bytefmt.ByteSize(uint64(backend.MaxSize))))
	}

	material := &api.Attestation_Material{
		MaterialType: input.Type,
		M: &api.Attestation_Material_Artifact_{
			Artifact: &api.Attestation_Material_Artifact{
				// TODO: remove once we know servers are not running server-side validation
				Id:        input.Name,
				Name:      result.filename,
				Digest:    result.digest,
				IsSubject: input.Output,
			},
		},
	}

	// 2 - Upload the file to CAS (unless skipped or inline backend)
	switch {
	case shouldSkipUpload:
		l.Debug().Str("backend", backend.Name).Msg("skipping upload per contract configuration")
		// Material is not uploaded, only metadata (digest, filename) is recorded
		material.UploadedToCas = false
	case backend.Uploader != nil:
		l.Debug().Str("backend", backend.Name).Msg("uploading")

		// Reuse the already-hashed reader resolved above to avoid a
		// redundant SHA256 pass inside Uploader.UploadFile.
		_, err = backend.Uploader.Upload(ctx, result.r, result.filename, result.digest)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrBaseUploadAndCraft, fmt.Errorf("uploading material: %w", err))
		}

		material.UploadedToCas = true
	default:
		l.Debug().Str("backend", backend.Name).Msg("storing inline")
		// or store it inline if no uploader is provided
		content, err := io.ReadAll(result.r)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrBaseUploadAndCraft, fmt.Errorf("reading file: %w", err))
		}

		material.InlineCas = true
		material.GetArtifact().Content = content
	}

	material.Annotations = map[string]string{
		AnnotationMaterialSize: strconv.FormatInt(result.size, 10),
	}

	return material, nil
}

type fileInfo struct {
	filename, digest string
	size             int64
	r                io.ReadCloser
}

// resolveContent returns the content to be stored for an artifact: normally the
// file on disk, or the bytes a crafter substituted for it. fileStats derives the
// filename from the path with os.FileInfo.Name, which is already the base name,
// so both branches record the same artifact name.
func resolveContent(artifactPath string, override []byte) (*fileInfo, error) {
	if override != nil {
		return fileStatsFromBytes(filepath.Base(artifactPath), override)
	}
	return fileStats(artifactPath)
}

// Returns the sha256 hash of the file, its size and an error
func fileStats(filepath string) (*fileInfo, error) {
	stat, err := os.Stat(filepath)
	if err != nil {
		return nil, err
	}

	f, err := os.Open(filepath)
	if err != nil {
		return nil, fmt.Errorf("can't open file to upload: %w", err)
	}

	hash, _, err := cr_v1.SHA256(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("generating digest: %w", err)
	}

	// Since we have already iterated on the file to calculate the digest
	// we need to rewind the file pointer
	_, err = f.Seek(0, io.SeekStart)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("rewinding file pointer: %w", err)
	}

	return &fileInfo{filename: stat.Name(), digest: hash.String(), size: stat.Size(), r: f}, nil
}

// fileStatsFromBytes builds a fileInfo from in-memory content, preserving the
// given filename. Used when the stored bytes differ from the bytes on disk: to
// craft a canonical representation of an empty file (emptyContentFallback), or
// to store a transformed copy of the artifact (contentOverride).
func fileStatsFromBytes(filename string, content []byte) (*fileInfo, error) {
	hash, _, err := cr_v1.SHA256(bytes.NewReader(content))
	if err != nil {
		return nil, fmt.Errorf("generating digest: %w", err)
	}
	return &fileInfo{
		filename: filename,
		digest:   hash.String(),
		size:     int64(len(content)),
		r:        io.NopCloser(bytes.NewReader(content)),
	}, nil
}

type Craftable interface {
	Craft(ctx context.Context, value string) (*CraftResult, error)
}

// CraftResult is what crafting an artifact yields.
type CraftResult struct {
	Material *api.Attestation_Material
	// Content is what the crafter scanned and stored, when it ran the artifact
	// through a transformation before storing it — today, an AI coding session
	// scanned for secrets, with any found redacted out of it. For such a material
	// the file on disk may no longer be the stored content, so anything that
	// needs to read the artifact back has to be given these bytes instead; what
	// they are then used for is the caller's business, and today they feed policy
	// evaluation, which must not see the data the transformation removed.
	//
	// nil when the crafter did not transform the artifact (every crafter but the
	// AI coding session, and that one when redaction is skipped): the content
	// resolves from the material or the file as usual.
	Content []byte
}

// craftResult wraps a crafted material, propagating an error unchanged. It keeps
// the crafters that store the artifact verbatim — all but the AI coding session —
// to a single-line return.
func craftResult(m *api.Attestation_Material, err error) (*CraftResult, error) {
	if err != nil {
		return nil, err
	}
	return &CraftResult{Material: m}, nil
}

// CraftingOpts contains options for crafting materials
type CraftingOpts struct {
	NoStrictValidation bool
	// SkipSecretRedaction stores evidence exactly as captured, without stripping
	// secrets out of it first. Only material types that redact honour it.
	SkipSecretRedaction bool
	// PIIRedaction replaces the personal data of the material types that hold it
	// with a placeholder. Today only the PR info material honours it.
	PIIRedaction bool
}

//nolint:gocyclo
func Craft(ctx context.Context, materialSchema *schemaapi.CraftingSchema_Material, value string, casBackend *casclient.CASBackend, ociAuth authn.Keychain, logger *zerolog.Logger, opts *CraftingOpts) (*CraftResult, error) {
	var crafter Craftable
	var err error

	if err := protovalidate.Validate(materialSchema); err != nil {
		return nil, fmt.Errorf("validating material: %w", err)
	}

	if opts == nil {
		opts = &CraftingOpts{}
	}

	switch materialSchema.Type {
	case schemaapi.CraftingSchema_Material_STRING:
		crafter, err = NewStringCrafter(materialSchema)
	case schemaapi.CraftingSchema_Material_CONTAINER_IMAGE:
		crafter, err = NewOCIImageCrafter(materialSchema, ociAuth, logger)
	case schemaapi.CraftingSchema_Material_ARTIFACT:
		crafter, err = NewArtifactCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_SBOM_CYCLONEDX_JSON:
		crafter, err = NewCyclonedxJSONCrafter(materialSchema, casBackend, logger, WithCycloneDXNoStrictValidation(opts.NoStrictValidation))
	case schemaapi.CraftingSchema_Material_SBOM_SPDX_JSON:
		crafter, err = NewSPDXJSONCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_JUNIT_XML:
		crafter, err = NewJUnitXMLCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_JACOCO_XML:
		crafter = NewJacocoCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_COBERTURA_XML:
		crafter = NewCoberturaCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_PITEST_XML:
		crafter = NewPitestCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_OPENVEX:
		crafter, err = NewOpenVEXCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CSAF_VEX:
		crafter, err = NewCSAFVEXCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CSAF_INFORMATIONAL_ADVISORY:
		crafter, err = NewCSAFInformationalAdvisoryCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CSAF_SECURITY_ADVISORY:
		crafter, err = NewCSAFSecurityAdvisoryCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CSAF_SECURITY_INCIDENT_RESPONSE:
		crafter, err = NewCSAFSecurityIncidentResponseCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_SARIF:
		crafter, err = NewSARIFCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_HELM_CHART:
		crafter, err = NewHelmChartCrafter(materialSchema, casBackend, ociAuth, logger)
	case schemaapi.CraftingSchema_Material_EVIDENCE:
		crafter, err = NewEvidenceCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_ATTESTATION:
		crafter, err = NewAttestationCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_GITLAB_SECURITY_REPORT:
		crafter, err = NewGitlabCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_ZAP_DAST_ZIP:
		crafter, err = NewZAPCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_BLACKDUCK_SCA_JSON:
		crafter, err = NewBlackduckSCAJSONCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_TWISTCLI_SCAN_JSON:
		crafter, err = NewTwistCLIScanCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_GHAS_CODE_SCAN:
		crafter, err = NewGHASCodeScanCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_GHAS_SECRET_SCAN:
		crafter, err = NewGHASSecretScanCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_GHAS_DEPENDENCY_SCAN:
		crafter, err = NewGHASDependencyScanCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_SLSA_PROVENANCE:
		crafter, err = NewSLSAProvenanceCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CHAINLOOP_RUNNER_CONTEXT:
		crafter, err = NewRunnerContextCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CHAINLOOP_PR_INFO:
		crafter, err = NewChainloopPRInfoCrafter(materialSchema, casBackend, logger, WithPRInfoPIIRedaction(opts.PIIRedaction))
	case schemaapi.CraftingSchema_Material_GITLEAKS_JSON:
		crafter, err = NewGitleaksReportCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_YELP_DETECT_SECRETS_BASELINE:
		crafter, err = NewDetectSecretsCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_SYSINTERNALS_SIGCHECK:
		crafter, err = NewSigcheckCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CHAINLOOP_AI_AGENT_CONFIG:
		crafter, err = NewChainloopAIAgentConfigCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CHAINLOOP_AI_CODING_SESSION:
		crafter, err = NewChainloopAICodingSessionCrafter(materialSchema, casBackend, logger, WithAICodingSessionSkipRedaction(opts.SkipSecretRedaction))
	case schemaapi.CraftingSchema_Material_CHAINLOOP_AI_SECURITY_CONTEXT:
		crafter, err = NewChainloopAISecurityContextCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_OPENAPI_SPEC:
		crafter, err = NewOpenAPICrafter(materialSchema, casBackend, logger, WithOpenAPINoStrictValidation(opts.NoStrictValidation))
	case schemaapi.CraftingSchema_Material_ASYNCAPI_SPEC:
		crafter, err = NewAsyncAPICrafter(materialSchema, casBackend, logger, WithAsyncAPINoStrictValidation(opts.NoStrictValidation))
	case schemaapi.CraftingSchema_Material_GRAPHQL_SPEC:
		crafter, err = NewGraphQLCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_SYSINTERNALS_ACCESSCHK:
		crafter, err = NewAccessChkCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CERTCC_DRANZER:
		crafter, err = NewDranzerCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_OSSF_SCORECARD_JSON:
		crafter, err = NewOSSFScorecardCrafter(materialSchema, casBackend, logger, WithOSSFScorecardNoStrictValidation(opts.NoStrictValidation))
	case schemaapi.CraftingSchema_Material_RADAMSA_REPORT:
		crafter, err = NewRadamsaReportCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_RADAMSA_CRASHES:
		crafter, err = NewRadamsaCrashesCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_TRUFFLEHOG_JSON:
		crafter, err = NewTrufflehogCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_CHECKMARX_JSON:
		crafter, err = NewCheckmarxCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_OVERSECURED_JSON:
		crafter, err = NewOversecuredCrafter(materialSchema, casBackend, logger)
	case schemaapi.CraftingSchema_Material_MSBUILD_LOG:
		crafter, err = NewMSBuildLogCrafter(materialSchema, casBackend, logger)
	default:
		return nil, fmt.Errorf("material of type %q not supported yet", materialSchema.Type)
	}

	if err != nil {
		return nil, err
	}

	res, err := crafter.Craft(ctx, value)
	if err != nil {
		return nil, fmt.Errorf("crafting material: %w", err)
	}
	m := res.Material

	m.AddedAt = timestamppb.New(time.Now())
	if m.Annotations == nil {
		m.Annotations = make(map[string]string)
	}

	for _, annotation := range materialSchema.Annotations {
		m.Annotations[annotation.Name] = annotation.Value
	}

	// Set the additional fields known in the context of the contract
	m.Id = materialSchema.Name
	m.Output = materialSchema.Output
	m.Required = !materialSchema.Optional

	return res, nil
}
