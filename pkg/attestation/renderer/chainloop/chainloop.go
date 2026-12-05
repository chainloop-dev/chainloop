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

package chainloop

import (
	"encoding/json"
	"fmt"
	"time"

	craftingpb "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	v1 "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	crv1 "github.com/google/go-containerregistry/pkg/v1"
	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

// TODO: Figure out a more appropriate meaning
const chainloopBuildType = "chainloop.dev/workflowrun/v0.1"

const builderIDFmt = "chainloop.dev/cli/%s@%s"

// NormalizablePredicate represents a common interface of how to extract materials and env vars
type NormalizablePredicate interface {
	GetAnnotations() map[string]string
	GetEnvVars() map[string]string
	GetMaterials() []*NormalizedMaterial
	GetRunLink() string
	GetMetadata() *Metadata
	GetPolicyEvaluations() map[string][]*PolicyEvaluation
	GetPolicyEvaluationsRef() *PolicyEvaluationsRef
	GetPolicyEvaluationStatus() *PolicyEvaluationStatus
}

type PolicyEvaluationStatus struct {
	// Whether we want to block the attestation on policy violations
	Strategy PolicyViolationBlockingStrategy
	// Whether the policy check was bypassed
	Bypassed bool
	// Whether the attestation was blocked due to policy violations
	Blocked bool
	// Whether the attestation has policy violations
	HasViolations bool
	// Whether the attestation has gated policy violations
	HasGatedViolations bool
	// HasGates is true when a gate fired or strategy is ENFORCED, independent
	// of whether gated violations were recorded.
	HasGates bool
	// Total number of policy evaluations
	EvaluationsCount int
	// Total number of policy violations across all evaluations
	ViolationsCount int
	// Number of evaluations that were skipped (did not run).
	SkippedCount int
	// Number of evaluations that passed: neither skipped nor with violations.
	PassedCount int
	// Number of suppressed violations across all evaluations.
	SuppressedCount int
}

type NormalizedMaterial struct {
	// Name of the Material
	Name string
	// Type of the Material
	Type string
	// filename of the artifact that was either uploaded or injected inline in "value"
	Filename string
	// Inline content for an artifact or string material (binary-safe)
	Value []byte
	// Hash of the Material
	Hash *crv1.Hash
	// Tag of the container image
	Tag string
	// Whether the Material was uploaded and available for download from CAS
	UploadedToCAS bool
	// Whether the Material was embedded inline in the attestation
	EmbeddedInline bool
	// Annotations contains all material annotations, both user-defined and
	// internal chainloop.* system annotations (e.g. chainloop.material.type,
	// chainloop.material.cas, chainloop.material.size, etc.)
	Annotations map[string]string
	// Referenced source component, for SBOMs, SARIF files, etc
	ReferencedSourceComponent *ReferencedSourceComponent
}

// Some materials such as SBOMs might have been generated from a source component
// For example, you might have generated an SBOM for a container image and this is the ifnormation
// name": "ghcr.io/chainloop-dev/chainloop/cli",
// type": "container",
// version": "sha256:bbfd27fcdb15c8082951dc59be2310a2a2e6b95e11002f8411e5918887faa607",
type ReferencedSourceComponent struct {
	// i.e container, file
	Type string `json:"type"`
	// i.e ghcr.io/chainloop-dev/chainloop/cli
	Name string `json:"name"`
	// i.e sha256:bbfd27fcdb15c8082951dc59be2310a2a2e6b95e11002f8411e5918887faa607
	// or a tag i.e v0.1.0
	Version string `json:"version"`
}

type ProvenancePredicateCommon struct {
	Metadata   *Metadata         `json:"metadata"`
	Builder    *builder          `json:"builder"`
	BuildType  string            `json:"buildType"`
	Env        map[string]string `json:"env,omitempty"`
	RunnerType string            `json:"runnerType"`
	RunnerURL  string            `json:"runnerURL,omitempty"`
	// Custom annotations
	Annotations map[string]string `json:"annotations,omitempty"`
	// Additional properties related to runner
	RunnerEnvironment      string      `json:"runnerEnvironment,omitempty"`
	RunnerAuthenticated    bool        `json:"runnerAuthenticated,omitempty"`
	RunnerWorkflowFilePath string      `json:"runnerWorkflowFilePath,omitempty"`
	Auth                   *Auth       `json:"auth,omitempty"`
	CASBackend             *CASBackend `json:"casBackend,omitempty"`
}

type Metadata struct {
	Name                     string     `json:"name"`
	Project                  string     `json:"project"`
	ProjectVersion           string     `json:"projectVersion"`
	ProjectVersionPrerelease bool       `json:"projectVersionPrerelease"`
	Team                     string     `json:"team"`
	InitializedAt            *time.Time `json:"initializedAt"`
	FinishedAt               *time.Time `json:"finishedAt"`
	WorkflowRunID            string     `json:"workflowRunID"`
	WorkflowID               string     `json:"workflowID"`
	WorkflowName             string     `json:"workflowName"`
	Organization             string     `json:"organization"`
	ContractName             string     `json:"contractName"`
	ContractVersion          string     `json:"contractVersion"`
}

type Maintainer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Auth struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type CASBackend struct {
	CASBackendID   string `json:"casBackendID"`
	CASBackendName string `json:"casBackendName"`
	Fallback       bool   `json:"fallback"`
}

type builderInfo struct {
	version, digest string
}

type builder struct {
	ID string `json:"id"`
}

type RendererCommon struct {
	predicateType string
	att           *v1.Attestation
	builder       *builderInfo
}

func predicateCommon(builderInfo *builderInfo, att *v1.Attestation) *ProvenancePredicateCommon {
	var (
		environment      string
		authenticated    bool
		workflowFilePath string
		auth             *Auth
		casBackend       *CASBackend
	)

	if att.RunnerEnvironment != nil {
		environment = att.RunnerEnvironment.GetEnvironment()
		authenticated = att.RunnerEnvironment.GetAuthenticated()
		workflowFilePath = att.RunnerEnvironment.GetWorkflowFilePath()
	}

	if att.Auth != nil {
		auth = &Auth{
			ID:      att.Auth.GetId(),
			Type:    att.Auth.GetType().String(),
			Name:    att.Auth.GetName(),
			Subject: att.Auth.GetSubject(),
		}
	}

	if att.CasBackend != nil {
		casBackend = &CASBackend{
			CASBackendID:   att.CasBackend.CasBackendId,
			CASBackendName: att.CasBackend.CasBackendName,
			Fallback:       att.CasBackend.Fallback,
		}
	}

	return &ProvenancePredicateCommon{
		BuildType:              chainloopBuildType,
		Builder:                &builder{ID: fmt.Sprintf(builderIDFmt, builderInfo.version, builderInfo.digest)},
		Metadata:               getChainloopMeta(att),
		Env:                    att.EnvVars,
		RunnerType:             att.GetRunnerType().String(),
		RunnerURL:              att.GetRunnerUrl(),
		Annotations:            att.Annotations,
		RunnerEnvironment:      environment,
		RunnerAuthenticated:    authenticated,
		RunnerWorkflowFilePath: workflowFilePath,
		Auth:                   auth,
		CASBackend:             casBackend,
	}
}

func getChainloopMeta(att *v1.Attestation) *Metadata {
	initializedAt := att.InitializedAt.AsTime()
	finishedAt := att.GetFinishedAt().AsTime()
	wfMeta := att.GetWorkflow()

	return &Metadata{
		InitializedAt:            &initializedAt,
		FinishedAt:               &finishedAt,
		Name:                     wfMeta.GetName(),
		Team:                     wfMeta.GetTeam(),
		Project:                  wfMeta.GetProject(),
		WorkflowRunID:            wfMeta.GetWorkflowRunId(),
		WorkflowID:               wfMeta.GetWorkflowId(),
		WorkflowName:             wfMeta.GetName(),
		Organization:             wfMeta.GetOrganization(),
		ContractName:             wfMeta.GetContractName(),
		ContractVersion:          wfMeta.GetSchemaRevision(),
		ProjectVersion:           wfMeta.GetVersion().GetVersion(),
		ProjectVersionPrerelease: wfMeta.GetVersion().GetPrerelease(),
	}
}

func ExtractStatement(envelope *dsse.Envelope) (*intoto.Statement, error) {
	decodedPayload, err := envelope.DecodeB64Payload()
	if err != nil {
		return nil, err
	}

	// 1 - Extract the in-toto statement
	statement := &intoto.Statement{}
	if err := protojson.Unmarshal(decodedPayload, statement); err != nil {
		return nil, fmt.Errorf("un-marshaling predicate: %w", err)
	}

	return statement, nil
}

// Extract the Chainloop attestation predicate from an encoded DSSE envelope
// NOTE: We return a NormalizablePredicate interface to allow for future versions
// of the predicate to be extracted without updating the consumer.
// Yes, having the producer define and return an interface is an anti-pattern.
// but it greatly simplifies the code since there are multiple consumers at different layers of the app
// and we expect predicates to evolve quickly
func ExtractPredicate(envelope *dsse.Envelope) (NormalizablePredicate, error) {
	// 1 - Extract the in-toto statement
	statement, err := ExtractStatement(envelope)
	if err != nil {
		return nil, fmt.Errorf("extracting statement: %w", err)
	}

	// 2 - Extract the Chainloop predicate from the in-toto statement
	return PredicateFromStatement(statement)
}

// PredicateFromStatement extracts the Chainloop attestation predicate from an in-toto statement
// that the caller already decoded, for callers that also read the statement itself.
func PredicateFromStatement(statement *intoto.Statement) (NormalizablePredicate, error) {
	switch statement.PredicateType {
	case PredicateTypeV02:
		var predicate ProvenancePredicateV02
		if err := extractPredicate(statement, &predicate); err != nil {
			return nil, fmt.Errorf("extracting predicate: %w", err)
		}

		return &predicate, nil
	default:
		return nil, fmt.Errorf("unsupported predicate type: %s", statement.PredicateType)
	}
}

func extractPredicate(statement *intoto.Statement, v *ProvenancePredicateV02) error {
	// Fix Policy Type field in old statements, converting from Enum int to its string representation.
	fixPolicyTypeField(statement)

	jsonPredicate, err := protojson.Marshal(statement.Predicate)
	if err != nil {
		return fmt.Errorf("un-marshaling predicate: %w", err)
	}

	if err := json.Unmarshal(jsonPredicate, v); err != nil {
		return fmt.Errorf("un-marshaling predicate: %w", err)
	}

	// Fix compatibility with old versions
	if v.PolicyEvaluationsFallback != nil {
		v.PolicyEvaluations = v.PolicyEvaluationsFallback
	}
	for _, v := range v.PolicyEvaluations {
		for _, ev := range v {
			if ev.MaterialNameFallback != "" {
				ev.MaterialName = ev.MaterialNameFallback
			}
			if ev.PolicyReferenceFallback != nil {
				ev.PolicyReference = ev.PolicyReferenceFallback
			}
		}
	}

	return nil
}

func fixPolicyTypeField(statement *intoto.Statement) {
	evs := statement.GetPredicate().GetFields()["policy_evaluations"]
	if evs == nil {
		return
	}
	for _, v := range evs.GetStructValue().GetFields() {
		for _, p := range v.GetListValue().GetValues() {
			typeField := p.GetStructValue().GetFields()["type"]
			if numberField, ok := typeField.GetKind().(*structpb.Value_NumberValue); ok {
				// it's an old statement, let's fix it
				typeField = structpb.NewStringValue(craftingpb.CraftingSchema_Material_MaterialType_name[int32(numberField.NumberValue)])
				p.GetStructValue().Fields["type"] = typeField
			}
		}
	}
}

// Implement NormalizablePredicate interface
func (p *ProvenancePredicateCommon) GetEnvVars() map[string]string {
	return p.Env
}

func (p *ProvenancePredicateCommon) GetRunLink() string {
	return p.RunnerURL
}

func (p *ProvenancePredicateCommon) GetAnnotations() map[string]string {
	return p.Annotations
}

func (p *ProvenancePredicateCommon) GetMetadata() *Metadata {
	return p.Metadata
}

const (
	// Subject names
	SubjectGitHead                               = "git.head"
	SubjectGitAnnotationAuthorEmail              = "author.email"
	SubjectGitAnnotationAuthorName               = "author.name"
	subjectGitAnnotationAuthorVerificationStatus = "author.verification_status"
	subjectGitAnnotationWhen                     = "date"
	subjectGitAnnotationMessage                  = "message"
	subjectGitAnnotationRemotes                  = "remotes"
	subjectGitAnnotationSignature                = "signature"
	subjectGitAnnotationSignatureAlgorithm       = "signature.algorithm"
)

// GitAuthor is the commit author that a git.head subject records
type GitAuthor struct {
	Name, Email string
}

// GitHeadAuthors returns the author of each git.head subject of a statement.
// A value that is not a string is returned in its JSON form, so that a caller
// that checks the values does not read it as empty.
func GitHeadAuthors(statement *intoto.Statement) []GitAuthor {
	var authors []GitAuthor
	for _, subject := range statement.GetSubject() {
		if subject.GetName() != SubjectGitHead {
			continue
		}

		fields := subject.GetAnnotations().GetFields()
		authors = append(authors, GitAuthor{
			Name:  annotationText(fields[SubjectGitAnnotationAuthorName]),
			Email: annotationText(fields[SubjectGitAnnotationAuthorEmail]),
		})
	}

	return authors
}

// annotationText returns the text of an annotation value: empty for a missing or
// null value, the string for a string, and the JSON form for any other kind.
func annotationText(v *structpb.Value) string {
	switch v.GetKind().(type) {
	case nil, *structpb.Value_NullValue:
		return ""
	case *structpb.Value_StringValue:
		return v.GetStringValue()
	default:
		b, err := protojson.Marshal(v)
		if err != nil {
			return v.String()
		}
		return string(b)
	}
}
