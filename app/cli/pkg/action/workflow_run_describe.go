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
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	attv1 "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/attestation/verifier"
	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/sigstore/cosign/v3/pkg/blob"
	"github.com/sigstore/cosign/v3/pkg/cosign"
	sigs "github.com/sigstore/cosign/v3/pkg/signature"
	"github.com/sigstore/sigstore/pkg/cryptoutils"
	"github.com/sigstore/sigstore/pkg/signature"
	sigdsee "github.com/sigstore/sigstore/pkg/signature/dsse"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type WorkflowRunDescribe struct {
	cfg *ActionsOpts
}

type WorkflowRunItemFull struct {
	WorkflowRun *WorkflowRunItem            `json:"workflowRun"`
	Workflow    *WorkflowItem               `json:"workflow"`
	Attestation *WorkflowRunAttestationItem `json:"attestation,omitempty"`
	Verified    bool                        `json:"verified"`
	// Progress events reported during the attestation. Unsigned, informational data.
	Events []*RunEvent `json:"events,omitempty"`
	// Progress of a run in progress, built by the control plane
	Progress *RunProgress `json:"progress,omitempty"`
}

type WorkflowRunAttestationItem struct {
	Envelope    *dsse.Envelope `json:"envelope"`
	Bundle      []byte         `json:"bundle"`
	statement   *intoto.Statement
	Materials   []*Material   `json:"materials,omitempty"`
	EnvVars     []*EnvVar     `json:"envvars,omitempty"`
	Annotations []*Annotation `json:"annotations,omitempty"`
	// Digest in CAS backend
	Digest string `json:"digest"`
	// Policy violations
	PolicyEvaluations map[string][]*PolicyEvaluation `json:"policy_evaluations,omitempty"`
	// Policy evaluation status
	PolicyEvaluationStatus *PolicyEvaluationStatus `json:"policy_evaluation_status,omitempty"`
	// Where the policy-evaluation bundle lives in the CAS backend, set whenever
	// the attestation carries one. When Inlined is false the evaluations above
	// are empty and must be fetched from there instead; PolicyEvaluationStatus
	// stays complete either way.
	PolicyEvaluationsRef *PolicyEvaluationsRef `json:"policy_evaluations_ref,omitempty"`
	// URL to view the attestation in the UI
	AttestationViewURL string `json:"attestation_view_url"`
}

type PolicyEvaluationStatus struct {
	Strategy           string `json:"strategy"`
	Bypassed           bool   `json:"bypassed"`
	Blocked            bool   `json:"blocked"`
	HasViolations      bool   `json:"has_violations"`
	HasGatedViolations bool   `json:"has_gated_violations"`
	// Canonical, server-computed status and counters. Status is empty for
	// runs that predate the server materializing the summary.
	Status     string `json:"status,omitempty"`
	Total      int    `json:"total"`
	Passed     int    `json:"passed"`
	Skipped    int    `json:"skipped"`
	Violated   int    `json:"violated"`
	Suppressed int    `json:"suppressed"`
	HasGates   bool   `json:"has_gates"`
}

type Material struct {
	Name           string        `json:"name"`
	Value          string        `json:"value"`
	RawValue       []byte        `json:"raw_value,omitempty"`
	Hash           string        `json:"hash"`
	Tag            string        `json:"tag"`
	Filename       string        `json:"filename"`
	Type           string        `json:"type"`
	Annotations    []*Annotation `json:"annotations,omitempty"`
	UploadedToCAS  bool          `json:"uploadedToCAS,omitempty"`
	EmbeddedInline bool          `json:"embeddedInline,omitempty"`
}

type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Annotation struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// PolicyEvaluationsRefReason explains why the evaluations were not included
// in the response. Empty when they were.
type PolicyEvaluationsRefReason string

const (
	// The bundle is larger than the server is willing to inline
	PolicyEvaluationsRefReasonTooLarge PolicyEvaluationsRefReason = "TOO_LARGE"
	// The bundle could not be resolved from the CAS backend
	PolicyEvaluationsRefReasonUnavailable PolicyEvaluationsRefReason = "UNAVAILABLE"
)

// PolicyEvaluationsRef points at a policy-evaluation bundle stored in a CAS
// backend. It is returned both alongside the evaluations and, when they could
// not be inlined, in their place.
type PolicyEvaluationsRef struct {
	Digest string `json:"digest"`
	// Size of the bundle in bytes, zero when it could not be determined
	SizeBytes int64                      `json:"size_bytes,omitempty"`
	MediaType string                     `json:"media_type,omitempty"`
	Reason    PolicyEvaluationsRefReason `json:"reason,omitempty"`
	// Whether the evaluations decoded from this bundle are also in the response
	Inlined bool `json:"inlined"`
}

type PolicyEvaluation struct {
	Name            string             `json:"name"`
	MaterialName    string             `json:"material_name,omitempty"`
	Body            string             `json:"body,omitempty"`
	Description     string             `json:"description,omitempty"`
	Annotations     map[string]string  `json:"annotations,omitempty"`
	Violations      []*PolicyViolation `json:"violations,omitempty"`
	PolicyReference *PolicyReference   `json:"policy_reference,omitempty"`
	With            map[string]string  `json:"with,omitempty"`
	Type            string             `json:"type"`
	Skipped         bool               `json:"skipped"`
	SkipReasons     []string           `json:"skip_reasons,omitempty"`
	Gate            bool               `json:"gate,omitempty"`
}

type PolicyViolation struct {
	Subject  string `json:"subject"`
	Message  string `json:"message"`
	Suppress bool   `json:"suppress,omitempty"`
	// Mirrors the oneof on the wire — exactly one pointer is set per
	// violation, or none for unstructured policies.
	Vulnerability    *attv1.PolicyVulnerabilityFinding    `json:"vulnerability,omitempty"`
	Sast             *attv1.PolicySASTFinding             `json:"sast,omitempty"`
	LicenseViolation *attv1.PolicyLicenseViolationFinding `json:"license_violation,omitempty"`
}

type PolicyReference struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

func (i *WorkflowRunAttestationItem) Statement() *intoto.Statement {
	return i.statement
}

func NewWorkflowRunDescribe(cfg *ActionsOpts) *WorkflowRunDescribe {
	return &WorkflowRunDescribe{cfg}
}

type WorkflowRunDescribeOpts struct {
	RunID, Digest           string
	Verify                  bool
	PublicKeyRef            string
	CertPath, CertChainPath string
}

func (action *WorkflowRunDescribe) Run(ctx context.Context, opts *WorkflowRunDescribeOpts) (*WorkflowRunItemFull, error) {
	client := pb.NewWorkflowRunServiceClient(action.cfg.CPConnection)

	req := &pb.WorkflowRunServiceViewRequest{}
	if opts.Digest != "" {
		req.Ref = &pb.WorkflowRunServiceViewRequest_Digest{Digest: opts.Digest}
	} else if opts.RunID != "" {
		req.Ref = &pb.WorkflowRunServiceViewRequest_Id{Id: opts.RunID}
	}

	resp, err := client.View(ctx, req)
	if err != nil {
		return nil, err
	}

	wr := resp.GetResult().GetWorkflowRun()
	wf := wr.GetWorkflow()

	item := &WorkflowRunItemFull{
		WorkflowRun: pbWorkflowRunItemToAction(wr),
		Workflow:    pbWorkflowItemToAction(wf),
	}

	if wr.FinishedAt != nil {
		item.WorkflowRun.FinishedAt = toTimePtr(wr.FinishedAt.AsTime())
	}

	// Progress and events are optional: without them, describe shows the run as before
	action.addRunProgress(ctx, client, wr.GetId(), item)

	att := resp.GetResult().GetAttestation()
	// The item does not have associated attestation
	if att == nil {
		return item, nil
	}

	envelope, err := decodeEnvelope(att.Envelope)
	if err != nil {
		return nil, err
	}

	if att.Bundle != nil {
		res, err := verifyBundle(ctx, att.Bundle, action.cfg)
		if err != nil {
			return nil, fmt.Errorf("bundle verification failed: %w", err)
		}
		item.Verified = res
	}

	if opts.Verify && !item.Verified {
		if err := verifyEnvelope(ctx, envelope, opts); err != nil {
			action.cfg.Logger.Debug().Err(err).Msg("verifying the envelope")
			return nil, errors.New("invalid signature, did you provide the right key?")
		}

		item.Verified = true
	}

	statement, err := chainloop.ExtractStatement(envelope)
	if err != nil {
		return nil, fmt.Errorf("extracting statement: %w", err)
	}

	envVars := make([]*EnvVar, 0, len(att.GetEnvVars()))
	for _, v := range att.GetEnvVars() {
		envVars = append(envVars, &EnvVar{Name: v.Name, Value: v.Value})
	}

	materials := make([]*Material, 0, len(att.GetMaterials()))
	for _, v := range att.GetMaterials() {
		materials = append(materials, materialPBToAction(v))
	}

	keys := make([]string, 0, len(att.GetAnnotations()))
	for k := range att.GetAnnotations() {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	annotations := make([]*Annotation, 0, len(att.GetAnnotations()))
	for _, k := range keys {
		annotations = append(annotations, &Annotation{
			Name: k, Value: att.GetAnnotations()[k],
		})
	}

	evaluations := make(map[string][]*PolicyEvaluation)
	for k, v := range att.GetPolicyEvaluations() {
		evs := make([]*PolicyEvaluation, 0)
		for _, ev := range v.Evaluations {
			evs = append(evs, policyEvaluationPBToAction(ev))
		}
		evaluations[k] = evs
	}

	policyEvaluationStatus := att.GetPolicyEvaluationStatus()
	summary := policyEvaluationStatus.GetSummary()

	// Left empty for runs that predate the server materializing the summary,
	// so consumers can tell "no policies" apart from "not reported".
	var summaryStatus string
	if summary != nil {
		summaryStatus = summary.GetStatus().String()
	}

	var attestationViewURL string
	baseUIDashboardURL := fetchUIDashboardURL(ctx, action.cfg.CPConnection, dashboardURLTimeout)
	if baseUIDashboardURL != "" {
		attestationViewURL = buildAttestationViewURL(baseUIDashboardURL, resp.GetResult().GetOrgName(), att.DigestInCasBackend)
	}

	item.Attestation = &WorkflowRunAttestationItem{
		Envelope:          envelope,
		Bundle:            att.GetBundle(),
		statement:         statement,
		EnvVars:           envVars,
		Materials:         materials,
		Annotations:       annotations,
		Digest:            att.DigestInCasBackend,
		PolicyEvaluations: evaluations,
		PolicyEvaluationStatus: &PolicyEvaluationStatus{
			Strategy:           policyEvaluationStatus.Strategy,
			Bypassed:           policyEvaluationStatus.Bypassed,
			Blocked:            policyEvaluationStatus.Blocked,
			HasViolations:      policyEvaluationStatus.HasViolations,
			HasGatedViolations: policyEvaluationStatus.HasGatedViolations,
			Status:             summaryStatus,
			Total:              int(summary.GetTotal()),
			Passed:             int(summary.GetPassed()),
			Skipped:            int(summary.GetSkipped()),
			Violated:           int(summary.GetViolated()),
			Suppressed:         int(summary.GetSuppressed()),
			HasGates:           summary.GetHasGates(),
		},
		PolicyEvaluationsRef: pbPolicyEvaluationsRefToAction(att.GetPolicyEvaluationsRef()),
		AttestationViewURL:   attestationViewURL,
	}

	return item, nil
}

func trustedRootPbToVerifier(resp *pb.GetTrustedRootResponse) (*verifier.TrustedRoot, error) {
	tr := &verifier.TrustedRoot{Keys: make(map[string][]*x509.Certificate), TimestampAuthorities: make(map[string][]*x509.Certificate)}
	for k, v := range resp.GetKeys() {
		for _, c := range v.Certificates {
			cert, err := cryptoutils.LoadCertificatesFromPEM(strings.NewReader(c))
			if err != nil {
				return nil, fmt.Errorf("loading certificate from PEM: %w", err)
			}
			tr.Keys[k] = append(tr.Keys[k], cert[0])
		}
	}
	for k, v := range resp.GetTimestampAuthorities() {
		for _, c := range v.Certificates {
			cert, err := cryptoutils.LoadCertificatesFromPEM(strings.NewReader(c))
			if err != nil {
				return nil, fmt.Errorf("loading certificate from PEM: %w", err)
			}
			tr.TimestampAuthorities[k] = append(tr.TimestampAuthorities[k], cert[0])
		}
	}
	return tr, nil
}

// pbPolicyEvaluationsRefToAction maps the reference to the policy-evaluation
// bundle. A reason the client does not recognize is reported as unavailable
// unless the server also inlined the evaluations, which is the more
// conservative rendering: it never promises that a download would succeed, and
// never invents a failure the server did not report.
func pbPolicyEvaluationsRefToAction(in *pb.PolicyEvaluationsRef) *PolicyEvaluationsRef {
	if in == nil {
		return nil
	}

	var reason PolicyEvaluationsRefReason
	switch in.GetReason() {
	case pb.PolicyEvaluationsRef_REASON_TOO_LARGE:
		reason = PolicyEvaluationsRefReasonTooLarge
	case pb.PolicyEvaluationsRef_REASON_UNAVAILABLE:
		reason = PolicyEvaluationsRefReasonUnavailable
	default:
		// An unrecognized reason next to inlined evaluations is no failure at
		// all; on its own it is one we cannot name.
		if !in.GetInlined() {
			reason = PolicyEvaluationsRefReasonUnavailable
		}
	}

	return &PolicyEvaluationsRef{
		Digest:    in.GetDigest(),
		SizeBytes: in.GetSizeBytes(),
		MediaType: in.GetMediaType(),
		Reason:    reason,
		Inlined:   in.GetInlined(),
	}
}

func policyEvaluationPBToAction(in *pb.PolicyEvaluation) *PolicyEvaluation {
	var pr *PolicyReference
	if in.PolicyReference != nil {
		pr = &PolicyReference{
			Name:   in.PolicyReference.Name,
			Digest: in.PolicyReference.Digest,
		}
	}
	violations := make([]*PolicyViolation, 0, len(in.Violations))
	for _, v := range in.Violations {
		out := &PolicyViolation{
			Subject:  v.Subject,
			Message:  v.Message,
			Suppress: v.GetSuppress(),
		}
		switch f := v.GetFinding().(type) {
		case *pb.PolicyViolation_Vulnerability:
			out.Vulnerability = f.Vulnerability
		case *pb.PolicyViolation_Sast:
			out.Sast = f.Sast
		case *pb.PolicyViolation_LicenseViolation:
			out.LicenseViolation = f.LicenseViolation
		}
		violations = append(violations, out)
	}
	return &PolicyEvaluation{
		Name:            in.Name,
		MaterialName:    in.MaterialName,
		Body:            in.Body,
		Description:     in.Description,
		Annotations:     in.Annotations,
		With:            in.With,
		Type:            in.Type,
		PolicyReference: pr,
		Violations:      violations,
		Skipped:         in.Skipped,
		SkipReasons:     in.SkipReasons,
		Gate:            in.Gate,
	}
}

func materialPBToAction(in *pb.AttestationItem_Material) *Material {
	// Prefer raw_value (binary-safe) when available.
	// Fall back to deprecated string value field for compatibility with
	// older control plane versions that don't populate raw_value.
	var value string
	if raw := in.GetRawValue(); len(raw) > 0 {
		if utf8.Valid(raw) {
			value = string(raw)
		}
	} else {
		value = in.GetValue() //nolint:staticcheck // fallback for older servers
	}

	m := &Material{
		Name:           in.Name,
		Value:          value,
		RawValue:       in.GetRawValue(),
		Type:           in.Type,
		Hash:           in.Hash,
		Tag:            in.Tag,
		UploadedToCAS:  in.UploadedToCas,
		Filename:       in.Filename,
		EmbeddedInline: in.EmbeddedInline,
	}

	// append annotations sorted
	if in.Annotations != nil {
		keys := make([]string, 0, len(in.Annotations))
		for k := range in.Annotations {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			m.Annotations = append(m.Annotations, &Annotation{Name: k, Value: in.Annotations[k]})
		}
	}

	return m
}

func verifyEnvelope(ctx context.Context, e *dsse.Envelope, opts *WorkflowRunDescribeOpts) error {
	if opts.PublicKeyRef == "" && opts.CertPath == "" {
		return fmt.Errorf("no public key or cert path specified")
	}

	var verifier signature.Verifier
	var err error
	if opts.PublicKeyRef != "" {
		verifier, err = sigs.PublicKeyFromKeyRef(ctx, opts.PublicKeyRef)
		if err != nil {
			return fmt.Errorf("invalid public key: %w", err)
		}
	}

	if opts.CertPath != "" {
		// Load cert from PEM
		certs, err := loadCertificates(opts.CertPath)
		if err != nil {
			return fmt.Errorf("loading certificate: %w", err)
		}

		var chain []*x509.Certificate
		if opts.CertChainPath != "" {
			chain, err = loadCertificates(opts.CertChainPath)
			if err != nil {
				return fmt.Errorf("loading certificate chain: %w", err)
			}
		}

		verifier, err = cosign.ValidateAndUnpackCertWithChain(certs[0], chain, &cosign.CheckOpts{IgnoreSCT: true})
		if err != nil {
			return fmt.Errorf("validating the certificate: %w", err)
		}
	}

	dsseVerifier, err := dsse.NewEnvelopeVerifier(&sigdsee.VerifierAdapter{SignatureVerifier: verifier})
	if err != nil {
		return fmt.Errorf("creating DSSE verifier: %w", err)
	}

	_, err = dsseVerifier.Verify(ctx, e)
	return err
}

func loadCertificates(certPath string) ([]*x509.Certificate, error) {
	cert, err := blob.LoadFileOrURL(certPath)
	if err != nil {
		return nil, fmt.Errorf("loading certificate: %w", err)
	}
	certs, err := cryptoutils.LoadCertificatesFromPEM(bytes.NewReader(cert))
	if err != nil {
		return nil, fmt.Errorf("loading certificates: %w", err)
	}

	return certs, nil
}

// RunEvent is a progress event of a run. It is unsigned, reported data, never part of the attestation.
type RunEvent struct {
	ID          string               `json:"id"`
	CreatedAt   *time.Time           `json:"created_at,omitempty"`
	Source      string               `json:"source"`
	Type        string               `json:"type"`
	Key         string               `json:"key"`
	Status      string               `json:"status"`
	Message     string               `json:"message,omitempty"`
	Attestation *RunEventAttestation `json:"attestation,omitempty"`
	Material    *RunEventMaterial    `json:"material,omitempty"`
	// Progress of a custom step, from repeated started events
	Progress *RunEventProgress `json:"progress,omitempty"`
}

// RunEventProgress is the progress of a step, for example 240 of 500 commits
type RunEventProgress struct {
	Current int64 `json:"current"`
	Total   int64 `json:"total"`
}

type RunEventAttestation struct {
	ContractName      string `json:"contract_name,omitempty"`
	ContractRevision  int32  `json:"contract_revision,omitempty"`
	RunnerType        string `json:"runner_type,omitempty"`
	RemoteState       bool   `json:"remote_state"`
	CLIVersion        string `json:"cli_version,omitempty"`
	AttestationDigest string `json:"attestation_digest,omitempty"`
	// results of the attestation policies evaluated at init
	Policies *RunEventPolicyCount `json:"policies,omitempty"`
}

type RunEventMaterial struct {
	Name             string               `json:"name"`
	MaterialType     string               `json:"material_type,omitempty"`
	Value            string               `json:"value,omitempty"`
	Digest           string               `json:"digest,omitempty"`
	InContract       bool                 `json:"in_contract"`
	AddedByCollector bool                 `json:"added_by_collector"`
	Policies         *RunEventPolicyCount `json:"policies,omitempty"`
	// Step is the key of the custom step that added the material
	Step string `json:"step,omitempty"`
}

type RunEventPolicyCount struct {
	Evaluated        int32    `json:"evaluated"`
	Passed           int32    `json:"passed"`
	Violated         int32    `json:"violated"`
	Skipped          int32    `json:"skipped"`
	ViolatedPolicies []string `json:"violated_policies,omitempty"`
}

// RunProgress is the progress of a run in progress, as the control plane builds it from
// the expected materials and the reported events
type RunProgress struct {
	// one row for each expected material, then the materials not in the contract
	Materials []*RunProgressMaterial `json:"materials"`
	// required materials, where a group of materials counts once
	RequiredTotal    int `json:"required_total"`
	RequiredProvided int `json:"required_provided"`
	// results of the attestation policies evaluated at init
	AttestationPolicies *RunEventPolicyCount `json:"attestation_policies,omitempty"`
}

type RunProgressMaterial struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	// required, optional, one_of_group, or not_in_contract
	Requirement string `json:"requirement"`
	// set when the material is one of a group, of which one is required
	Group string `json:"group,omitempty"`
	// missing, provided, or failed
	Status string `json:"status"`
	// value and policy results of the last successful add
	Value    string               `json:"value,omitempty"`
	Policies *RunEventPolicyCount `json:"policies,omitempty"`
	// error of the last add, when it failed
	LastError      string `json:"last_error,omitempty"`
	FailedAttempts int    `json:"failed_attempts,omitempty"`
}

// Values of RunProgressMaterial
const (
	RunMaterialRequired      = "required"
	RunMaterialOptional      = "optional"
	RunMaterialOneOfGroup    = "one_of_group"
	RunMaterialNotInContract = "not_in_contract"

	RunMaterialMissing  = "missing"
	RunMaterialProvided = "provided"
	RunMaterialFailed   = "failed"
)

func pbRunEventToAction(in *pb.WorkflowRunEvent) *RunEvent {
	out := &RunEvent{
		ID:      in.GetId(),
		Source:  strings.ToLower(strings.TrimPrefix(in.GetSource().String(), "SOURCE_")),
		Type:    strings.ToLower(strings.TrimPrefix(in.GetType().String(), "TYPE_")),
		Key:     in.GetKey(),
		Status:  strings.ToLower(strings.TrimPrefix(in.GetStatus().String(), "STATUS_")),
		Message: in.GetMessage(),
	}

	if in.GetCreatedAt() != nil {
		out.CreatedAt = toTimePtr(in.GetCreatedAt().AsTime())
	}

	if a := in.GetAttestation(); a != nil {
		out.Attestation = &RunEventAttestation{
			ContractName: a.GetContractName(), ContractRevision: a.GetContractRevision(), RunnerType: a.GetRunnerType(),
			RemoteState: a.GetRemoteState(), CLIVersion: a.GetCliVersion(), AttestationDigest: a.GetAttestationDigest(),
			Policies: pbRunEventPolicyCountToAction(a.GetPolicies()),
		}
	}

	if m := in.GetMaterial(); m != nil {
		out.Material = &RunEventMaterial{
			Name: m.GetName(), MaterialType: m.GetMaterialType(), Value: m.GetValue(), Digest: m.GetDigest(),
			InContract: m.GetInContract(), AddedByCollector: m.GetAddedByCollector(), Policies: pbRunEventPolicyCountToAction(m.GetPolicies()),
			Step: m.GetStep(),
		}
	}

	if p := in.GetCustom().GetProgress(); p != nil {
		out.Progress = &RunEventProgress{Current: p.GetCurrent(), Total: p.GetTotal()}
	}

	return out
}

func pbRunEventPolicyCountToAction(in *pb.WorkflowRunEvent_PolicyCounts) *RunEventPolicyCount {
	if in == nil {
		return nil
	}

	return &RunEventPolicyCount{
		Evaluated: in.GetEvaluated(), Passed: in.GetPassed(), Violated: in.GetViolated(), Skipped: in.GetSkipped(),
		ViolatedPolicies: in.GetViolatedPolicies(),
	}
}

// RunStepName is the name of a step shown to the user: the key with no automatic prefix
func RunStepName(key string) string {
	if material, ok := strings.CutPrefix(key, runEventKeyMaterialPrefix); ok {
		return material
	}

	return strings.TrimPrefix(key, runEventKeyPrefix)
}

var (
	pbToActionRunMaterialRequirement = map[pb.WorkflowRunProgress_Requirement]string{
		pb.WorkflowRunProgress_REQUIREMENT_REQUIRED:        RunMaterialRequired,
		pb.WorkflowRunProgress_REQUIREMENT_OPTIONAL:        RunMaterialOptional,
		pb.WorkflowRunProgress_REQUIREMENT_ONE_OF_GROUP:    RunMaterialOneOfGroup,
		pb.WorkflowRunProgress_REQUIREMENT_NOT_IN_CONTRACT: RunMaterialNotInContract,
	}
	pbToActionRunMaterialStatus = map[pb.WorkflowRunProgress_Status]string{
		pb.WorkflowRunProgress_STATUS_MISSING:  RunMaterialMissing,
		pb.WorkflowRunProgress_STATUS_PROVIDED: RunMaterialProvided,
		pb.WorkflowRunProgress_STATUS_FAILED:   RunMaterialFailed,
	}
)

// addRunProgress adds the events and the progress of the run to the item. An older control
// plane does not have the call, and an error never fails describe.
func (action *WorkflowRunDescribe) addRunProgress(ctx context.Context, client pb.WorkflowRunServiceClient, runID string, item *WorkflowRunItemFull) {
	resp, err := client.GetProgress(ctx, &pb.WorkflowRunServiceGetProgressRequest{WorkflowRunId: runID})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			action.cfg.Logger.Debug().Err(err).Msg("the control plane does not support run progress")
		} else {
			action.cfg.Logger.Warn().Err(err).Msg("failed to retrieve the progress of the run")
		}
		return
	}

	for _, e := range resp.GetEvents() {
		item.Events = append(item.Events, pbRunEventToAction(e))
	}
	item.Progress = pbRunProgressToAction(resp.GetProgress())
}

func pbRunProgressToAction(in *pb.WorkflowRunProgress) *RunProgress {
	if in == nil {
		return nil
	}

	out := &RunProgress{
		RequiredTotal: int(in.GetRequiredTotal()), RequiredProvided: int(in.GetRequiredProvided()),
		AttestationPolicies: pbRunEventPolicyCountToAction(in.GetAttestationPolicies()),
		Materials:           make([]*RunProgressMaterial, 0, len(in.GetMaterials())),
	}
	for _, m := range in.GetMaterials() {
		out.Materials = append(out.Materials, &RunProgressMaterial{
			Name: m.GetName(), Type: m.GetMaterialType(),
			Requirement: pbToActionRunMaterialRequirement[m.GetRequirement()],
			Group:       m.GetGroup(),
			Status:      pbToActionRunMaterialStatus[m.GetStatus()],
			Value:       m.GetValue(), Policies: pbRunEventPolicyCountToAction(m.GetPolicies()),
			LastError: m.GetLastError(), FailedAttempts: int(m.GetFailedAttempts()),
		})
	}

	return out
}
