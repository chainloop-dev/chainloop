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

package action

import (
	"context"
	"errors"
	"fmt"
	"strings"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/policies"
	"google.golang.org/grpc"
)

type AttestationAddOpts struct {
	*ActionsOpts
	ArtifactsCASConn   *grpc.ClientConn
	CASURI             string
	CASCAPath          string // optional CA certificate for the CAS connection
	ConnectionInsecure bool
	// OCI registry credentials used for CONTAINER_IMAGE material type
	RegistryServer, RegistryUsername, RegistryPassword string
	LocalStatePath                                     string
	// NoStrictValidation skips strict schema validation
	NoStrictValidation bool
	// SkipSecretRedaction uploads evidence that would normally be scrubbed
	// exactly as captured. The bypass is recorded in the attestation.
	SkipSecretRedaction bool
	// MaxExtractEntries limits the number of entries extracted from an archive.
	// Zero defaults to materials.DefaultArchiveLimits().MaxEntries.
	MaxExtractEntries int
	// MaxExtractSize limits the total uncompressed bytes extracted from an archive.
	// Zero defaults to materials.DefaultArchiveLimits().MaxTotalSize.
	MaxExtractSize int64
	// Replace overwrites a material that already exists in the attestation
	// with the same name. Without it, adding such a material fails.
	Replace bool
	// Step is the key of the custom step that adds the material. It shows the material
	// in that step of the timeline. It is progress data only.
	Step string
}

type newCrafterOpts struct {
	cpConnection *grpc.ClientConn
	opts         []crafter.NewOpt
}

type AttestationAdd struct {
	*ActionsOpts
	casURI string
	// optional CA certificate for the CAS connection
	casCAPath          string
	connectionInsecure bool
	localStatePath     string
	maxExtractEntries  int
	maxExtractSize     int64
	replace            bool
	// step is the custom step of the material events, empty for none. The event recorder checks it.
	step string
	*newCrafterOpts
}

func NewAttestationAdd(cfg *AttestationAddOpts) (*AttestationAdd, error) {
	opts := []crafter.NewOpt{crafter.WithLogger(&cfg.Logger)}
	if cfg.RegistryServer != "" && cfg.RegistryUsername != "" && cfg.RegistryPassword != "" {
		cfg.Logger.Debug().Str("server", cfg.RegistryServer).Str("username", cfg.RegistryUsername).Msg("using OCI registry credentials")
		opts = append(opts, crafter.WithOCIAuth(cfg.RegistryServer, cfg.RegistryUsername, cfg.RegistryPassword))
	}
	if cfg.NoStrictValidation {
		opts = append(opts, crafter.WithNoStrictValidation(cfg.NoStrictValidation))
	}
	if cfg.SkipSecretRedaction {
		cfg.Logger.Warn().Msg("secret redaction is disabled, evidence will be stored exactly as captured")
		opts = append(opts, crafter.WithSkipSecretRedaction(cfg.SkipSecretRedaction))
	}

	defaults := materials.DefaultArchiveLimits()
	maxEntries := cfg.MaxExtractEntries
	if maxEntries <= 0 {
		maxEntries = defaults.MaxEntries
	}
	maxSize := cfg.MaxExtractSize
	if maxSize <= 0 {
		maxSize = defaults.MaxTotalSize
	}

	return &AttestationAdd{
		ActionsOpts:        cfg.ActionsOpts,
		newCrafterOpts:     &newCrafterOpts{cpConnection: cfg.CPConnection, opts: opts},
		casURI:             cfg.CASURI,
		casCAPath:          cfg.CASCAPath,
		connectionInsecure: cfg.ConnectionInsecure,
		localStatePath:     cfg.LocalStatePath,
		maxExtractEntries:  maxEntries,
		maxExtractSize:     maxSize,
		replace:            cfg.Replace,
		step:               cfg.Step,
	}, nil
}

var ErrAttestationNotInitialized = errors.New("attestation not yet initialized")

// withMaterialExistsHint tells the user how to solve a duplicate material name.
func withMaterialExistsHint(err error) error {
	if errors.Is(err, crafter.ErrMaterialAlreadyExists) {
		return fmt.Errorf("%w: use a different --name, or pass --replace to overwrite it", err)
	}

	return err
}

func (action *AttestationAdd) Run(ctx context.Context, attestationID, materialName, materialValue, materialType string, annotations map[string]string, policyInputFiles []*PolicyInputFromFile, policyInputs []*PolicyInput) ([]*AttestationStatusMaterial, error) {
	// initialize the crafter. If attestation-id is provided we assume the attestation is performed using remote state
	crafter, err := newCrafter(&newCrafterStateOpts{enableRemoteState: (attestationID != ""), localStatePath: action.localStatePath}, action.CPConnection, action.opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load crafter: %w", err)
	}

	// Resolve runtime policy inputs from the provided files and inline values
	// before adding the material, so a malformed file aborts the add early.
	runtimeInputs, err := buildRuntimeInputs(policyInputFiles, policyInputs)
	if err != nil {
		return nil, err
	}

	if initialized, err := crafter.AlreadyInitialized(ctx, attestationID); err != nil {
		return nil, fmt.Errorf("checking if attestation is already initialized: %w", err)
	} else if !initialized {
		return nil, ErrAttestationNotInitialized
	}

	if err := crafter.LoadCraftingState(ctx, attestationID); err != nil {
		action.Logger.Err(err).Msg("loading existing attestation")
		return nil, err
	}

	// Progress events are best effort, they never change the result of the add
	events := newRunEventRecorderFromState(action.CPConnection, crafter.CraftingState.CraftingState, action.Logger).withStep(action.step)
	results, err := action.addMaterial(ctx, crafter, attestationID, materialName, materialValue, materialType, annotations, policyInputFiles, runtimeInputs)
	if err != nil {
		_ = events.Record(ctx, materialFailedEvent(crafter, materialName, materialType, materialValue, err))
		return nil, err
	}

	recordMaterialEvents(ctx, events, crafter, materialName, materialType, materialValue, results)

	return results, nil
}

// recordMaterialEvents records the events of a successful add. A large archive records one
// summary event, so that it does not use up the events of the run. An archive add also records
// the EVIDENCE material that stores the archive itself.
func recordMaterialEvents(ctx context.Context, events *runEventRecorder, c *crafter.Crafter, materialName, materialType, materialValue string, results []*AttestationStatusMaterial) {
	if len(results) > runEventMaxArchiveMaterials {
		_ = events.Record(ctx, archiveAddedEvent(c, materialName, materialType, materialValue, results))
	} else {
		for _, r := range results {
			_ = events.Record(ctx, materialAddedEvent(c, r, false))
		}
	}

	if format, err := shouldExplode(materialType, materialValue); err == nil && format != materials.ArchiveNone {
		if archive := archiveEvidenceMaterial(c, results); archive != nil {
			_ = events.Record(ctx, materialAddedEvent(c, archive, false))
		}
	}
}

// addMaterial adds the material, or the materials of an archive, to the loaded crafting state
func (action *AttestationAdd) addMaterial(ctx context.Context, crafter *crafter.Crafter, attestationID, materialName, materialValue, materialType string, annotations map[string]string, policyInputFiles []*PolicyInputFromFile, runtimeInputs *policies.RuntimeInputs) ([]*AttestationStatusMaterial, error) {
	// Default to inline CASBackend and override if we are not in dry-run mode
	casBackend := &casclient.CASBackend{
		Name: "not-set",
	}

	// Define CASbackend information based on the API response
	if !crafter.CraftingState.GetDryRun() {
		client := pb.NewAttestationServiceClient(action.CPConnection)
		workflowRunID := crafter.CraftingState.GetAttestation().GetWorkflow().GetWorkflowRunId()
		_, connectionCloserFn, getCASBackendErr := getCASBackend(ctx, client, workflowRunID, action.casCAPath, action.casURI, action.connectionInsecure, action.Logger, casBackend, action.CLIVersion)
		if getCASBackendErr != nil {
			return nil, fmt.Errorf("failed to get CAS backend: %w", getCASBackendErr)
		}
		if connectionCloserFn != nil {
			// nolint: errcheck
			defer connectionCloserFn()
		}
	}

	// Add material to the attestation crafting state based on if the material is contract free or not.
	// The checks are performed in the following order:
	// 1. If materialName is empty and materialType is empty, we don't know anything about the material so, we add it with auto-detected kind and random name
	// 2. If materialName is not empty, check if the material is in the contract. If it is, add material from contract
	// 2.1. If materialType is empty, try to guess the material kind with auto-detected kind and materialName
	// 3. If materialType is not empty, add material contract free with materialType and materialName
	addOpts := materialAddOpts(runtimeInputs, action.replace)

	// Explode path: --kind set, value is a (non-archive-native) archive.
	format, err := shouldExplode(materialType, materialValue)
	if err != nil {
		return nil, fmt.Errorf("detecting archive: %w", err)
	}
	if format != materials.ArchiveNone {
		if len(policyInputFiles) > 0 {
			// The runtime inputs still apply to every exploded material's policy
			// evaluation (they flow through addOpts); only the per-input EVIDENCE
			// materials are not recorded on the explode path.
			action.Logger.Warn().Msg("policy input files apply to policy evaluation but are not recorded as evidence materials when expanding an archive")
		}
		limits := materials.ArchiveLimits{MaxEntries: action.maxExtractEntries, MaxTotalSize: action.maxExtractSize}
		// AddMaterialsFromArchive also records the source archive as an EVIDENCE
		// material cross-linked with the exploded materials, all in one atomic
		// commit — nothing is persisted unless the whole set succeeds.
		mts, err := crafter.AddMaterialsFromArchive(ctx, attestationID, materialType, materialName, materialValue, format, casBackend, annotations, limits, withSourceArchiveEvidence(addOpts)...)
		if err != nil {
			return nil, fmt.Errorf("adding materials from archive: %w", err)
		}

		results := make([]*AttestationStatusMaterial, 0, len(mts))
		for _, mt := range mts {
			r, err := attMaterialToAction(mt)
			if err != nil {
				return nil, fmt.Errorf("converting material to action: %w", err)
			}
			results = append(results, r)
		}
		return results, nil
	}

	var mt *api.Attestation_Material
	switch {
	case materialName == "" && materialType == "":
		mt, err = crafter.AddMaterialContactFreeWithAutoDetectedKind(ctx, attestationID, "", materialValue, casBackend, annotations, addOpts...)
		if err == nil {
			action.Logger.Info().Str("kind", mt.MaterialType.String()).Msg("material kind detected")
		}
	case materialName != "":
		switch {
		// If the material is in the contract, add it from the contract
		case crafter.IsMaterialInContract(materialName):
			mt, err = crafter.AddMaterialFromContract(ctx, attestationID, materialName, materialValue, casBackend, annotations, addOpts...)
		// If the material is not in the contract and the materialType is not provided, add material contract free with auto-detected kind, guessing the kind
		case materialType == "":
			mt, err = crafter.AddMaterialContactFreeWithAutoDetectedKind(ctx, attestationID, materialName, materialValue, casBackend, annotations, addOpts...)
			if err == nil {
				action.Logger.Info().Str("kind", mt.MaterialType.String()).Msg("material kind detected")
			}
		// If the material is not in the contract and has a materialType, add material contract free with the provided materialType
		default:
			mt, err = crafter.AddMaterialContractFree(ctx, attestationID, materialType, materialName, materialValue, casBackend, annotations, addOpts...)
		}
	default:
		mt, err = crafter.AddMaterialContractFree(ctx, attestationID, materialType, materialName, materialValue, casBackend, annotations, addOpts...)
	}

	if err != nil {
		return nil, fmt.Errorf("adding material: %w", withMaterialExistsHint(err))
	}

	// Record each source file as an EVIDENCE material, cross-linked to the
	// evaluated material so the exemption set itself is attested.
	if err := action.addPolicyInputEvidence(ctx, crafter, attestationID, mt, policyInputFiles, casBackend); err != nil {
		return nil, fmt.Errorf("recording policy input evidence: %w", err)
	}

	materialResult, err := attMaterialToAction(mt)
	if err != nil {
		return nil, fmt.Errorf("converting material to action: %w", err)
	}

	return []*AttestationStatusMaterial{materialResult}, nil
}

// shouldExplode decides whether an att-add should explode the value into many
// materials: only when the kind is explodable (SBOM/SARIF) and the value is a
// supported archive. It returns ArchiveNone for every other kind so a regular
// zip provided as e.g. ARTIFACT or EVIDENCE is recorded whole.
func shouldExplode(materialType, value string) (materials.ArchiveFormat, error) {
	// Only explode kinds that have a meaningful "bundle of the same kind"
	// archive form (SBOM, SARIF). Any other kind — including ARTIFACT and
	// EVIDENCE — records the archive whole even when the value is a zip/tar.
	if !materials.IsExplodableKind(materialType) {
		return materials.ArchiveNone, nil
	}
	return materials.DetectArchive(value)
}

// materialAddOpts builds the crafter add options: whether a material with the
// same name can be replaced, plus the runtime inputs when there are any.
// Defined at package scope so it can name the crafter package (the Run method
// shadows it with a local variable).
func materialAddOpts(runtimeInputs *policies.RuntimeInputs, replace bool) []crafter.AddOpt {
	opts := make([]crafter.AddOpt, 0, 2)
	opts = append(opts, crafter.WithReplace(replace))
	if runtimeInputs == nil || (len(runtimeInputs.Global) == 0 && len(runtimeInputs.Scoped) == 0 &&
		len(runtimeInputs.GlobalOverride) == 0 && len(runtimeInputs.ScopedOverride) == 0) {
		return opts
	}
	return append(opts, crafter.WithRuntimeInputs(runtimeInputs))
}

// withSourceArchiveEvidence extends opts so an archive explode also records the
// source archive as evidence. Defined at package scope so it can reference the
// crafter package, which the `crafter` local in Run() shadows.
func withSourceArchiveEvidence(opts []crafter.AddOpt) []crafter.AddOpt {
	return append(opts, crafter.WithSourceArchiveEvidence())
}

// buildRuntimeInputs reads each policy input file and combines it with the
// inline --policy-input values, returning them grouped for the policy engine.
// File inputs (--policy-input-from-file) go under Global/Scoped and are
// newline-joined via policies.MergeRuntimeInputs so repeated inputs merge using
// the multi-value encoding the engine expects (it splits inputs back on newlines
// and commas). Inline values (--policy-input) go under GlobalOverride/ScopedOverride
// and replace the contract value instead of appending, keeping a scalar override
// a scalar. As with contract-declared arguments, individual append values must
// not embed those delimiters; path globs, the intended use, never do.
func buildRuntimeInputs(policyInputFiles []*PolicyInputFromFile, policyInputs []*PolicyInput) (*policies.RuntimeInputs, error) {
	if len(policyInputFiles) == 0 && len(policyInputs) == 0 {
		return nil, nil
	}

	ri := &policies.RuntimeInputs{
		Global:         map[string]string{},
		Scoped:         map[string]map[string]string{},
		GlobalOverride: map[string]string{},
		ScopedOverride: map[string]map[string]string{},
	}

	for _, pif := range policyInputFiles {
		values, err := ExtractColumnValues(pif.File, pif.Column)
		if err != nil {
			return nil, fmt.Errorf("extracting %q from %q: %w", pif.Column, pif.File, err)
		}

		addAppendInput(ri, pif.Policy, pif.Input, strings.Join(values, "\n"))
	}

	for _, pi := range policyInputs {
		addOverrideInput(ri, pi.Policy, pi.Input, pi.Value)
	}

	return ri, nil
}

// addAppendInput accumulates an append-mode runtime input. Unscoped entries go
// to Global; policy-scoped entries to their own Scoped[policy] map. Because
// global and scoped values live in separate maps they never collide here even
// when they share an input name; forPolicy is what later merges a policy's
// scoped values over Global.
func addAppendInput(ri *policies.RuntimeInputs, policy, input, value string) {
	add := map[string]string{input: value}
	if policy == "" {
		ri.Global = policies.MergeRuntimeInputs(ri.Global, add)
	} else {
		ri.Scoped[policy] = policies.MergeRuntimeInputs(ri.Scoped[policy], add)
	}
}

// addOverrideInput records a replace-mode runtime input. When the same key is
// supplied more than once the last value wins, since a replace — unlike an
// append — has no meaningful accumulation.
func addOverrideInput(ri *policies.RuntimeInputs, policy, input, value string) {
	if policy == "" {
		ri.GlobalOverride[input] = value
		return
	}
	if ri.ScopedOverride[policy] == nil {
		ri.ScopedOverride[policy] = map[string]string{}
	}
	ri.ScopedOverride[policy][input] = value
}

// addPolicyInputEvidence adds each policy input file as an EVIDENCE material,
// cross-linked with the evaluated material in both directions via the
// chainloop.material.references annotation: each evidence material points at the
// subject, and the subject points back at all of its evidence materials. The
// exact policy input the file fed is recorded in the chainloop.material.policy_input
// annotation (the material name carries only a sanitized form of it).
func (action *AttestationAdd) addPolicyInputEvidence(ctx context.Context, c *crafter.Crafter, attestationID string, subject *api.Attestation_Material, policyInputFiles []*PolicyInputFromFile, casBackend *casclient.CASBackend) error {
	names := policyInputEvidenceNames(subject.GetId(), policyInputFiles)

	// Reverse edge: point the subject back at its evidence materials. The
	// subject is the same in-memory object held in the crafting state, so this
	// is persisted when the evidence materials below are written.
	addReference(subject, names...)

	for i, pif := range policyInputFiles {
		annotations := map[string]string{
			materials.AnnotationMaterialReferences: subject.GetId(),
			materials.AnnotationPolicyInput:        pif.Input,
		}

		// The evidence of a replaced material replaces its previous evidence too.
		if _, err := c.AddMaterialContractFree(ctx, attestationID, schemaapi.CraftingSchema_Material_EVIDENCE.String(), names[i], pif.File, casBackend, annotations, crafter.WithReplace(action.replace)); err != nil {
			return fmt.Errorf("adding evidence material %q: %w", names[i], withMaterialExistsHint(err))
		}
	}

	return nil
}

// addReference appends the given material names to m's chainloop.material.references
// annotation (comma-separated), preserving any existing references and skipping
// duplicates.
func addReference(m *api.Attestation_Material, names ...string) {
	if len(names) == 0 {
		return
	}
	if m.Annotations == nil {
		m.Annotations = make(map[string]string)
	}
	m.Annotations[materials.AnnotationMaterialReferences] = materials.AppendReferences(m.Annotations[materials.AnnotationMaterialReferences], names...)
}

// policyInputEvidenceNames derives the evidence material name for each policy
// input file, in order, as "<material>-<input>". The input name is sanitized to
// a valid material-name part (lowercase; runs of characters outside [a-z0-9]
// collapsed to a single "-"), since material names must match
// ^[a-z0-9]([-a-z0-9]*[a-z0-9])?$ and input names may contain e.g. underscores
// ("ignored_paths" -> "ignored-paths"). When two files map to the same
// sanitized name, a "-<n>" suffix keeps them unique so no record is
// overwritten. The exact input name is preserved in the
// chainloop.material.policy_input annotation.
func policyInputEvidenceNames(materialName string, policyInputFiles []*PolicyInputFromFile) []string {
	base := make([]string, len(policyInputFiles))
	count := make(map[string]int, len(policyInputFiles))
	for i, pif := range policyInputFiles {
		base[i] = materialName + "-" + sanitizeMaterialNamePart(pif.Input)
		count[base[i]]++
	}

	names := make([]string, len(policyInputFiles))
	seen := make(map[string]int, len(policyInputFiles))
	for i, b := range base {
		if count[b] > 1 {
			seen[b]++
			names[i] = fmt.Sprintf("%s-%d", b, seen[b])
		} else {
			names[i] = b
		}
	}

	return names
}

// sanitizeMaterialNamePart sanitizes s into a valid material-name component via
// materials.SanitizeMaterialName, falling back to "input" if nothing usable
// remains.
func sanitizeMaterialNamePart(s string) string {
	if name := materials.SanitizeMaterialName(s); name != "" {
		return name
	}
	return "input"
}

// GetPolicyEvaluations is a Wrapper around the getPolicyEvaluations
func (action *AttestationAdd) GetPolicyEvaluations(ctx context.Context, attestationID string) (map[string][]*PolicyEvaluation, error) {
	crafter, err := newCrafter(&newCrafterStateOpts{enableRemoteState: (attestationID != ""), localStatePath: action.localStatePath}, action.CPConnection, action.opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load crafter: %w", err)
	}

	if initialized, err := crafter.AlreadyInitialized(ctx, attestationID); err != nil {
		return nil, fmt.Errorf("checking if attestation is already initialized: %w", err)
	} else if !initialized {
		return nil, ErrAttestationNotInitialized
	}

	if err := crafter.LoadCraftingState(ctx, attestationID); err != nil {
		action.Logger.Err(err).Msg("loading existing attestation")
		return nil, err
	}

	policyEvaluations, _ := getPolicyEvaluations(crafter)

	return policyEvaluations, nil
}
