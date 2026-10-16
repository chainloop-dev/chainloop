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

package biz

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/auditor/events"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/pagination"
	"github.com/chainloop-dev/chainloop/pkg/attestation"
	attestationapi "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/attestation/verifier"
	"github.com/chainloop-dev/chainloop/pkg/cache/attestationbundle"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	"github.com/sigstore/sigstore/pkg/cryptoutils"
	"google.golang.org/protobuf/encoding/protojson"

	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/go-kratos/kratos/v2/log"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/uuid"
	intoto "github.com/in-toto/attestation/go/v1"
)

var workflowRunTracer = otelx.Tracer("chainloop-controlplane", "biz/workflowrun")

type WorkflowRun struct {
	ID                    uuid.UUID
	State, Reason         string
	CreatedAt, FinishedAt *time.Time
	Workflow              *Workflow
	RunURL, RunnerType    string
	ContractVersionID     uuid.UUID
	Attestation           *Attestation
	CASBackends           []*CASBackend
	// The revision of the contract that was used
	ContractRevisionUsed int
	// The max revision of the contract at the time of the run
	ContractRevisionLatest int
	ProjectVersion         *ProjectVersion
	// Whether the run has policy violations (nil if no policies were evaluated)
	HasPolicyViolations *bool
	// Canonical policy outcome summary (nil if no policies were evaluated or if
	// the row predates the policy-summary materialization change).
	PolicyStatus *chainloop.PolicyStatusSummary
	// SandboxIdentity is the verified identity of the Chainloop sandbox that started the run, if any
	SandboxIdentity *SandboxIdentity
}

type Attestation struct {
	Envelope *dsse.Envelope
	Bundle   []byte
	Digest   string
}

type WorkflowRunWithContract struct {
	*WorkflowRun
	*WorkflowContractVersion
}

type WorkflowRunStatus string

const (
	WorkflowRunInitialized WorkflowRunStatus = "initialized"
	WorkflowRunSuccess     WorkflowRunStatus = "success"
	WorkflowRunError       WorkflowRunStatus = "error"
	WorkflowRunExpired     WorkflowRunStatus = "expired"
	WorkflowRunCancelled   WorkflowRunStatus = "canceled"
)

type WorkflowRunRepoCreateResult struct {
	Run     *WorkflowRun
	Project *Project
	// VersionCreated reports that the run created the project version.
	VersionCreated bool
	// VersionPromoted reports that the run promoted an already existing project
	// version to be the latest one. Mutually exclusive with VersionCreated.
	VersionPromoted bool
}

type WorkflowRunRepo interface {
	Create(ctx context.Context, opts *WorkflowRunRepoCreateOpts) (*WorkflowRunRepoCreateResult, error)
	FindByID(ctx context.Context, ID uuid.UUID) (*WorkflowRun, error)
	FindByAttestationDigest(ctx context.Context, digest string) (*WorkflowRun, error)
	FindByIDInOrg(ctx context.Context, orgID, ID uuid.UUID) (*WorkflowRun, error)
	MarkAsFinished(ctx context.Context, ID uuid.UUID, status WorkflowRunStatus, reason string) error
	// SaveAttestationBundle persists the digest and bundle. When
	// blockReleasedVersions is set it transactionally rejects the write if the
	// run's project version is already released (prerelease == false), locking
	// the version row so the check is atomic with the write.
	SaveAttestationBundle(ctx context.Context, ID uuid.UUID, digest string, bundle []byte, blockReleasedVersions bool) error
	// SaveAttestationDigest records the attestation digest on the workflow run
	// without writing a row in the attestation table. Used when the bundle is
	// stored exclusively in CAS. blockReleasedVersions behaves as in
	// SaveAttestationBundle.
	SaveAttestationDigest(ctx context.Context, ID uuid.UUID, digest string, blockReleasedVersions bool) error
	GetBundle(ctx context.Context, wrID uuid.UUID) ([]byte, error)
	UpdatePolicyStatus(ctx context.Context, ID uuid.UUID, summary *chainloop.PolicyStatusSummary) error
	List(ctx context.Context, orgID uuid.UUID, f *RunListFilters, p *pagination.CursorOptions) ([]*WorkflowRun, string, error)
	// List the runs that have not finished and are older than a given time
	ListNotFinishedOlderThan(ctx context.Context, olderThan time.Time, limit int) ([]*WorkflowRun, error)
	// Set run as expired. It returns ErrFailedPrecondition when the run is no longer in progress
	Expire(ctx context.Context, id uuid.UUID) error
}

type WorkflowRunUseCase struct {
	wfRunRepo    WorkflowRunRepo
	wfRepo       WorkflowRepo
	orgRepo      OrganizationRepo
	contractRepo WorkflowContractRepo
	logger       *log.Helper
	auditorUC    *AuditorUseCase

	signingUseCase *SigningUseCase
	bundleCache    *attestationbundle.Cache
	casClient      CASClient
	casMappingUC   *CASMappingUseCase
}

type WorkflowRunUseCaseOpts struct {
	WfrRepo      WorkflowRunRepo
	WfRepo       WorkflowRepo
	OrgRepo      OrganizationRepo
	ContractRepo WorkflowContractRepo
	SigningUC    *SigningUseCase
	AuditorUC    *AuditorUseCase
	Logger       log.Logger
	BundleCache  *attestationbundle.Cache
	CASClient    CASClient
	CASMappingUC *CASMappingUseCase
}

func NewWorkflowRunUseCase(opts *WorkflowRunUseCaseOpts) (*WorkflowRunUseCase, error) {
	logger := opts.Logger
	if logger == nil {
		logger = log.NewStdLogger(io.Discard)
	}

	return &WorkflowRunUseCase{
		wfRunRepo:      opts.WfrRepo,
		wfRepo:         opts.WfRepo,
		orgRepo:        opts.OrgRepo,
		contractRepo:   opts.ContractRepo,
		auditorUC:      opts.AuditorUC,
		signingUseCase: opts.SigningUC,
		logger:         log.NewHelper(logger),
		bundleCache:    opts.BundleCache,
		casClient:      opts.CASClient,
		casMappingUC:   opts.CASMappingUC,
	}, nil
}

type PromObservable interface {
	ObserveAttestationIfNeeded(ctx context.Context, run *WorkflowRun, status WorkflowRunStatus) bool
}

type WorkflowRunExpirerUseCase struct {
	wfRunRepo      WorkflowRunRepo
	PromObservable PromObservable
	runEvents      *WorkflowRunEventUseCase
	logger         *log.Helper
}

const (
	defaultWorkflowRunExpirationWindow        = time.Hour
	defaultWorkflowRunExpirationCheckInterval = time.Minute
	defaultWorkflowRunEventsRetention         = 90 * 24 * time.Hour
	// number of old run events deleted in each batch of a sweep
	workflowRunEventsDeleteBatchSize = 1000
)

type WorkflowRunExpirerOpts struct {
	// Maximum time threshold for what a workflowRun will be considered expired. Defaults to 1 hour.
	ExpirationWindow time.Duration
	// Interval between expiration sweeps. Defaults to 1 minute.
	CheckInterval time.Duration
	// Age after which the progress events of the runs are deleted. Defaults to 90 days.
	EventsRetention time.Duration
}

func NewWorkflowRunExpirerUseCase(wfrRepo WorkflowRunRepo, po PromObservable, runEvents *WorkflowRunEventUseCase, logger log.Logger) *WorkflowRunExpirerUseCase {
	logger = log.With(logger, "component", "biz.WorkflowRunExpirer")
	return &WorkflowRunExpirerUseCase{wfRunRepo: wfrRepo, PromObservable: po, runEvents: runEvents, logger: log.NewHelper(logger)}
}

func resolveWorkflowRunExpirerOpts(opts *WorkflowRunExpirerOpts) WorkflowRunExpirerOpts {
	resolved := WorkflowRunExpirerOpts{
		ExpirationWindow: defaultWorkflowRunExpirationWindow,
		CheckInterval:    defaultWorkflowRunExpirationCheckInterval,
		EventsRetention:  defaultWorkflowRunEventsRetention,
	}
	if opts == nil {
		return resolved
	}
	if opts.ExpirationWindow > 0 {
		resolved.ExpirationWindow = opts.ExpirationWindow
	}
	if opts.CheckInterval > 0 {
		resolved.CheckInterval = opts.CheckInterval
	}
	if opts.EventsRetention > 0 {
		resolved.EventsRetention = opts.EventsRetention
	}

	return resolved
}

func (uc *WorkflowRunExpirerUseCase) Run(ctx context.Context, opts *WorkflowRunExpirerOpts) {
	resolvedOpts := resolveWorkflowRunExpirerOpts(opts)
	timer := time.NewTimer(0)

	go func() {
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				threshold := time.Now().Add(-resolvedOpts.ExpirationWindow)

				if err := uc.ExpirationSweep(ctx, threshold); err != nil {
					uc.logger.Error(err)
				}

				if err := uc.EventsRetentionSweep(ctx, time.Now().Add(-resolvedOpts.EventsRetention)); err != nil {
					uc.logger.Error(err)
				}
			}

			timer.Reset(resolvedOpts.CheckInterval)
		}
	}()

	uc.logger.Infof("periodic check enabled. interval=%s, expirationWindow=%s, eventsRetention=%s", resolvedOpts.CheckInterval, resolvedOpts.ExpirationWindow, resolvedOpts.EventsRetention)
}

// EventsRetentionSweep deletes the progress events created before olderThan. The runs stay.
func (uc *WorkflowRunExpirerUseCase) EventsRetentionSweep(ctx context.Context, olderThan time.Time) error {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunExpirerUseCase.EventsRetentionSweep")
	defer span.End()

	if uc.runEvents == nil {
		return nil
	}

	n, err := uc.runEvents.DeleteOlderThan(ctx, olderThan, workflowRunEventsDeleteBatchSize)
	if err != nil {
		return err
	}

	if n > 0 {
		uc.logger.Debugf("deleted %d workflow run events older than %s", n, olderThan.Format(time.RFC822))
	}

	return nil
}

// ExpirationSweep looks for runs older than the provider time and marks them as expired
func (uc *WorkflowRunExpirerUseCase) ExpirationSweep(ctx context.Context, olderThan time.Time) error {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunExpirerUseCase.ExpirationSweep")
	defer span.End()

	uc.logger.Debugf("expiration sweep - runs older than %s", olderThan.Format(time.RFC822))

	const maxNumberOfRunsToExpire = 100
	toExpire, err := uc.wfRunRepo.ListNotFinishedOlderThan(ctx, olderThan, maxNumberOfRunsToExpire)
	if err != nil {
		return err
	}

	for _, r := range toExpire {
		if err := uc.wfRunRepo.Expire(ctx, r.ID); err != nil {
			// The run finished during the sweep, so it did not expire
			if IsErrFailedPrecondition(err) {
				continue
			}
			return err
		}

		// Record the attestation in the prometheus registry if applicable
		_ = uc.PromObservable.ObserveAttestationIfNeeded(ctx, r, WorkflowRunExpired)
		uc.logger.Debugf("run with id=%q createdAt=%q expired!\n", r.ID, r.CreatedAt.Format(time.RFC822))
	}

	return nil
}

type WorkflowRunCreateOpts struct {
	WorkflowID             string
	ContractRevision       *WorkflowContractWithVersion
	RunnerRunURL           string
	RunnerType             string
	CASBackendID           uuid.UUID
	ProjectVersion         string
	UseLatestVersion       bool
	RequireExistingVersion bool
	MarkAsLatest           *bool
	// BlockReleasedVersions rejects creating a run against an already-released
	// (prerelease == false) project version. Set from the org-level setting.
	BlockReleasedVersions bool
	// SandboxIdentity is the verified identity of the Chainloop sandbox that starts the run, if any
	SandboxIdentity *SandboxIdentity
}

type WorkflowRunRepoCreateOpts struct {
	WorkflowID, SchemaVersionID  uuid.UUID
	RunURL, RunnerType           string
	Backends                     []uuid.UUID
	LatestRevision, UsedRevision int
	ProjectVersion               string
	UseLatestVersion             bool
	RequireExistingVersion       bool
	MarkAsLatest                 *bool
	// BlockReleasedVersions rejects creating a run against an already-released
	// (prerelease == false) project version.
	BlockReleasedVersions bool
	// SandboxIdentity is the verified identity of the Chainloop sandbox that starts the run, if any
	SandboxIdentity *SandboxIdentity
}

// Create will add a new WorkflowRun, associate it to a schemaVersion and increment the counter in the associated workflow
func (uc *WorkflowRunUseCase) Create(ctx context.Context, opts *WorkflowRunCreateOpts) (*WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.Create")
	defer span.End()

	workflowUUID, err := uuid.Parse(opts.WorkflowID)
	if err != nil {
		return nil, err
	}

	if opts.CASBackendID == uuid.Nil {
		return nil, errors.New("CASBackendID cannot be nil")
	}

	if opts.ContractRevision == nil {
		return nil, errors.New("contract revision cannot be nil")
	}

	contractRevision := opts.ContractRevision

	if opts.UseLatestVersion && opts.ProjectVersion != "" {
		return nil, NewErrValidationStr("cannot specify both a project version and use-latest-version")
	}

	if opts.MarkAsLatest != nil && opts.UseLatestVersion {
		return nil, NewErrValidationStr("--mark-latest and --latest-version are mutually exclusive")
	}

	// Treat empty version as the default for backward compatibility with old clients
	if opts.ProjectVersion == "" && !opts.UseLatestVersion {
		opts.ProjectVersion = DefaultVersionName
	}

	if opts.ProjectVersion != "" {
		if err := ValidateVersion(opts.ProjectVersion); err != nil {
			return nil, err
		}
	}

	// For now we only associate the workflow run to one backend.
	// This might change in the future so we prepare the data layer to support an array of associated backends
	backends := []uuid.UUID{opts.CASBackendID}
	result, err := uc.wfRunRepo.Create(ctx,
		&WorkflowRunRepoCreateOpts{
			WorkflowID:             workflowUUID,
			SchemaVersionID:        contractRevision.Version.ID,
			RunURL:                 opts.RunnerRunURL,
			RunnerType:             opts.RunnerType,
			Backends:               backends,
			LatestRevision:         contractRevision.Contract.LatestRevision,
			UsedRevision:           contractRevision.Version.Revision,
			ProjectVersion:         opts.ProjectVersion,
			UseLatestVersion:       opts.UseLatestVersion,
			RequireExistingVersion: opts.RequireExistingVersion,
			MarkAsLatest:           opts.MarkAsLatest,
			BlockReleasedVersions:  opts.BlockReleasedVersions,
			SandboxIdentity:        opts.SandboxIdentity,
		})
	if err != nil {
		return nil, err
	}

	// Report the project version transition this run caused, if any.
	switch {
	case result.VersionCreated && uc.auditorUC != nil && result.Project != nil:
		uc.auditorUC.Dispatch(ctx, &events.ProjectVersionCreated{
			ProjectBase: &events.ProjectBase{
				ProjectID:   &result.Project.ID,
				ProjectName: result.Project.Name,
			},
			VersionID:  &result.Run.ProjectVersion.ID,
			Version:    result.Run.ProjectVersion.Version,
			Prerelease: result.Run.ProjectVersion.Prerelease,
		}, &result.Project.OrgID)
	case result.VersionPromoted:
		dispatchProjectVersionPromoted(ctx, uc.auditorUC, result.Project, result.Run.ProjectVersion)
	}

	return result.Run, nil
}

// The workflowRun belongs to the provided workflowRun
func (uc *WorkflowRunUseCase) ExistsInWorkflow(ctx context.Context, workflowID, id string) (bool, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.ExistsInWorkflow")
	defer span.End()

	runUUID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}

	res, err := uc.wfRunRepo.FindByID(ctx, runUUID)
	if err != nil {
		return false, err
	}

	return res != nil && res.Workflow.ID.String() == workflowID, nil
}

func (uc *WorkflowRunUseCase) MarkAsFinished(ctx context.Context, id string, status WorkflowRunStatus, reason string) error {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.MarkAsFinished")
	defer span.End()

	runID, err := uuid.Parse(id)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	return uc.wfRunRepo.MarkAsFinished(ctx, runID, status, reason)
}

// SaveAttestationOption customises how SaveAttestation persists the bundle.
type SaveAttestationOption func(*saveAttestationOptions)

type saveAttestationOptions struct {
	skipBundlePersistence bool
}

// WithSkipBundlePersistence instructs SaveAttestation to record the digest on
// the workflow run without writing the bundle bytes to the attestation table.
// The caller must ensure the bundle is durably stored elsewhere (typically in
// CAS) before invoking SaveAttestation with this option.
func WithSkipBundlePersistence() SaveAttestationOption {
	return func(o *saveAttestationOptions) {
		o.skipBundlePersistence = true
	}
}

// runOrg returns the organization that owns the run, or nil when the run has no workflow loaded.
func (uc *WorkflowRunUseCase) runOrg(ctx context.Context, run *WorkflowRun) (*Organization, error) {
	if run.Workflow == nil {
		return nil, nil
	}

	org, err := uc.orgRepo.FindByID(ctx, run.Workflow.OrgID)
	if err != nil {
		return nil, fmt.Errorf("finding organization: %w", err)
	} else if org == nil {
		return nil, NewErrNotFound("organization")
	}

	return org, nil
}

// validatePredicate runs the checks on the content of a pushed attestation that
// do not depend on how it is stored. Both SaveAttestation and the pre-CAS
// ValidateAttestationContract call it, so they reach the same verdict.
// org is the organization of the run, nil when the run has no workflow loaded.
// It returns the contract schema it validated against.
func (uc *WorkflowRunUseCase) validatePredicate(ctx context.Context, run *WorkflowRun, org *Organization, predicate chainloop.NormalizablePredicate) (*schemaapi.CraftingSchema, error) {
	schema, err := uc.validateAgainstContract(ctx, run, predicate)
	if err != nil {
		return nil, err
	}

	if err := validateEnvVarRedaction(org, predicate); err != nil {
		return nil, err
	}

	return schema, nil
}

// validateEnvVarRedaction rejects an attestation that stores a clear value for an
// env var that the organization redacts.
//
// The CLI applies the redaction before it signs the attestation, so an older or
// modified client can push the real value. The check uses the organization
// setting at push time.
func validateEnvVarRedaction(org *Organization, predicate chainloop.NormalizablePredicate) error {
	if org == nil {
		return nil
	}

	names, err := org.EnvVarRedaction.Names()
	if err != nil {
		return fmt.Errorf("resolving env var redaction: %w", err)
	}

	if violations := envredaction.Violations(predicate.GetEnvVars(), names); len(violations) > 0 {
		return NewErrValidation(fmt.Errorf(
			"environment variables %s must have the value %s because of the organization env var redaction setting. Update the Chainloop CLI, or run the attestation again if the setting changed during the run",
			strings.Join(violations, ", "), envredaction.RedactedValue))
	}

	return nil
}

// ValidateAttestationContract checks a bundle's signature and the contract
// revision pinned on its workflow run without persisting anything.
//
// SaveAttestation runs the same checks and is the authoritative one, since it
// sits on the path every attestation takes. This entry point exists for callers
// that push the bundle to a CAS backend before calling SaveAttestation: without
// it, a rejected attestation would already have left a blob behind in CAS.
func (uc *WorkflowRunUseCase) ValidateAttestationContract(ctx context.Context, runID string, bundle []byte) error {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.ValidateAttestationContract")
	defer span.End()

	id, err := uuid.Parse(runID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	run, err := uc.wfRunRepo.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("finding workflow run: %w", err)
	} else if run == nil {
		return NewErrNotFound("workflow run")
	}

	if err := uc.verifyAttestationToStore(ctx, run, bundle); err != nil {
		return err
	}

	dsseEnv, err := attestation.DSSEEnvelopeFromBundleBytes(bundle)
	if err != nil {
		return fmt.Errorf("extracting DSSE envelope: %w", err)
	}

	predicate, err := chainloop.ExtractPredicate(dsseEnv)
	if err != nil {
		return fmt.Errorf("extracting predicate: %w", err)
	}

	if err := validateSandboxRunnerInEnvelope(run, dsseEnv, predicate); err != nil {
		return err
	}

	org, err := uc.runOrg(ctx, run)
	if err != nil {
		return err
	}

	_, err = uc.validatePredicate(ctx, run, org, predicate)
	return err
}

// validateSandboxRunnerInEnvelope runs validateSandboxRunner on the statement of the envelope.
func validateSandboxRunnerInEnvelope(run *WorkflowRun, dsseEnv *dsse.Envelope, predicate chainloop.NormalizablePredicate) error {
	statement, err := chainloop.ExtractStatement(dsseEnv)
	if err != nil {
		return fmt.Errorf("extracting statement: %w", err)
	}

	return validateSandboxRunner(run, statement, predicate)
}

// validateSandboxRunner rejects an attestation of the Chainloop sandbox runner that claims more
// than the verified sandbox identity of its run holds (R-006). The CLI applies the same rules,
// but a changed CLI can claim anything, so the control plane is the authority. Other runners
// keep their behavior.
func validateSandboxRunner(run *WorkflowRun, statement *intoto.Statement, predicate chainloop.NormalizablePredicate) error {
	sandbox := schemaapi.CraftingSchema_Runner_CHAINLOOP_SANDBOX.String()
	if run.RunnerType != sandbox && predicate.GetRunnerType() != sandbox {
		return nil
	}

	if predicate.GetRunnerAuthenticated() && run.SandboxIdentity == nil {
		return NewErrValidationStr("the attestation claims an authenticated sandbox runner, but its workflow run has no verified sandbox identity")
	}

	for _, v := range chainloop.GitHeadVerifications(statement) {
		if !run.SandboxIdentity.HoldsCommitVerification(v.Commit, v.Status) {
			return NewErrValidationStr("the attestation records a commit verification that the sandbox identity of its workflow run does not hold")
		}
	}

	return nil
}

// validateAgainstContract rejects an attestation that does not satisfy the
// contract revision pinned on the workflow run when it was initialized.
//
// The CLI runs the same check before pushing, but it signs the bundle with the
// same client that decided whether to run it, so a valid signature says nothing
// about contract compliance. The control plane is the authority here.
// It returns the contract schema it validated against.
func (uc *WorkflowRunUseCase) validateAgainstContract(ctx context.Context, run *WorkflowRun, predicate chainloop.NormalizablePredicate) (*schemaapi.CraftingSchema, error) {
	// Every run created through the attestation init endpoint pins a contract
	// revision, so a run without one is an integrity problem rather than a
	// reason to skip the check.
	if run.ContractVersionID == uuid.Nil {
		return nil, NewErrValidation(errors.New("workflow run has no contract revision associated"))
	}

	contract, err := uc.contractRepo.FindVersionByID(ctx, run.ContractVersionID)
	if err != nil {
		return nil, fmt.Errorf("finding contract version: %w", err)
	} else if contract == nil || contract.Version == nil || contract.Version.Schema == nil {
		return nil, NewErrNotFound("contract version")
	}

	// Schema is the v1 form of the contract and is populated for v2 contracts
	// too, so this covers both contract formats. A revision we cannot read is an
	// error rather than an empty contract: treating it as "nothing required"
	// would silently wave the attestation through.
	schema := contract.Version.Schema.Schema
	if schema == nil {
		return nil, NewErrValidation(fmt.Errorf("contract revision %d could not be read", run.ContractRevisionUsed))
	}

	craftedNames := make(map[string]struct{}, len(predicate.GetMaterials()))
	for _, m := range predicate.GetMaterials() {
		craftedNames[m.Name] = struct{}{}
	}

	if err := attestationapi.ValidateMaterialsPresence(schema.GetMaterials(), craftedNames); err != nil {
		return nil, NewErrValidation(fmt.Errorf("attestation does not satisfy contract revision %d: %w", run.ContractRevisionUsed, err))
	}

	return schema, nil
}

func (uc *WorkflowRunUseCase) SaveAttestation(ctx context.Context, id string, bundle []byte, opts ...SaveAttestationOption) (*v1.Hash, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.SaveAttestation")
	defer span.End()

	options := &saveAttestationOptions{}
	for _, opt := range opts {
		opt(options)
	}

	runID, err := uuid.Parse(id)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	// Resolve the run so we can tell whether the owning organization blocks
	// attestations on released versions. The actual prerelease check is done
	// transactionally at persistence time so it is atomic with the write.
	run, err := uc.wfRunRepo.FindByID(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("finding workflow run: %w", err)
	} else if run == nil {
		return nil, NewErrNotFound("workflow run")
	}

	org, err := uc.runOrg(ctx, run)
	if err != nil {
		return nil, err
	}

	// Whether the org rejects new attestations targeting already-released
	// (immutable) project versions. The actual prerelease check happens
	// transactionally at persistence time (see the repo SaveAttestation* methods)
	// so it is atomic with the write and can't be bypassed by a concurrent release.
	blockReleasedVersions := org != nil && org.BlockAttestationsOnReleasedVersions

	// calculate the content digest
	// Todo: this should be calculated in the use case
	digest, _, err := v1.SHA256(bytes.NewReader(bundle))
	if err != nil {
		return nil, fmt.Errorf("failed to calculate SHA256 of attestation: %w", err)
	}

	dsseEnv, err := attestation.DSSEEnvelopeFromBundleBytes(bundle)
	if err != nil {
		return nil, fmt.Errorf("extracting DSSE envelope: %w", err)
	}

	// extract statement to run some validations in the content
	predicate, err := chainloop.ExtractPredicate(dsseEnv)
	if err != nil {
		return nil, fmt.Errorf("extracting predicate: %w", err)
	}

	if err := uc.verifyAttestationToStore(ctx, run, bundle); err != nil {
		return nil, err
	}

	// Run some validations on the predicate
	// Attestations can include dependent attestations, and we want to make sure they exist in the system
	// Find any material of kind attestation and make sure they exist already
	for _, m := range predicate.GetMaterials() {
		if m.Type == schemaapi.CraftingSchema_Material_ATTESTATION.String() {
			run, err := uc.wfRunRepo.FindByAttestationDigest(ctx, m.Hash.String())
			if err != nil {
				return nil, fmt.Errorf("finding attestation: %w", err)
			} else if run == nil {
				return nil, NewErrValidation(fmt.Errorf("dependent attestation not found: %s", m.Hash))
			}
		}
	}

	if err := validateSandboxRunnerInEnvelope(run, dsseEnv, predicate); err != nil {
		return nil, err
	}

	contractSchema, err := uc.validatePredicate(ctx, run, org, predicate)
	if err != nil {
		return nil, err
	}

	if options.skipBundlePersistence {
		if err := uc.wfRunRepo.SaveAttestationDigest(ctx, runID, digest.String(), blockReleasedVersions); err != nil {
			return nil, fmt.Errorf("saving attestation digest: %w", err)
		}
	} else {
		if err := uc.wfRunRepo.SaveAttestationBundle(ctx, runID, digest.String(), bundle, blockReleasedVersions); err != nil {
			return nil, fmt.Errorf("saving attestation bundle: %w", err)
		}
	}

	// Compute and persist the canonical policy status summary so the list
	// handler can render a status badge without pulling the full attestation.
	policyStatus := predicate.GetPolicyEvaluationStatus()
	// A CLI without support for contract enforcement renders the attestation as
	// advisory, so mark it enforced to keep the run status true to the contract.
	if contractSchema.GetPolicies().GetGate() {
		if enforced, changed := policyStatus.Enforced(); changed {
			policyStatus = enforced
			uc.logger.Warnf("workflow run %s: the contract enforces policies but the attestation does not, the CLI might not support contract enforcement", runID)
		}
	}

	summary := chainloop.DerivePolicyStatusSummary(policyStatus)
	if err := uc.wfRunRepo.UpdatePolicyStatus(ctx, runID, &summary); err != nil {
		return nil, fmt.Errorf("updating policy status: %w", err)
	}

	return &digest, nil
}

type RunListFilters struct {
	WorkflowID             *uuid.UUID
	VersionID              *uuid.UUID
	Status                 WorkflowRunStatus
	ProjectIDs             []uuid.UUID
	PolicyViolationsFilter *bool
	// Filter by canonical policy status. When both PolicyStatus and
	// PolicyViolationsFilter are set, PolicyStatus takes precedence.
	PolicyStatus *chainloop.PolicyStatus
	// Filter by whether the run had gates in effect. Orthogonal to
	// PolicyStatus — a PASSED run can still have had gates.
	PolicyHasGates *bool
}

// List the workflowruns associated with an org and optionally filtered by a workflow
func (uc *WorkflowRunUseCase) List(ctx context.Context, orgID string, f *RunListFilters, p *pagination.CursorOptions) ([]*WorkflowRun, string, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.List")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, "", NewErrInvalidUUID(err)
	}

	// Workflow and version filters are independent dimensions and compose as an
	// AND: a run carries both a workflow edge and a version_id column, so
	// "runs of workflow X at version Y" is a well-formed query. The version is
	// a globally-unique UUID, so it doesn't need a project to disambiguate it.
	return uc.wfRunRepo.List(ctx, orgUUID, f, p)
}

// Returns the workflow run with the provided ID if it belongs to the org
func (uc *WorkflowRunUseCase) GetByIDInOrg(ctx context.Context, orgID, runID string) (*WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.GetByIDInOrg")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	runUUID, err := uuid.Parse(runID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	wfRun, err := uc.wfRunRepo.FindByIDInOrg(ctx, orgUUID, runUUID)
	if err != nil {
		return nil, fmt.Errorf("finding workflow run: %w", err)
	}

	// if available, add attestation from attestation bundles
	if err = uc.addAttestationFromBundle(ctx, wfRun); err != nil {
		return nil, fmt.Errorf("retrieving attestation from bundle: %w", err)
	}

	return wfRun, nil
}

type VerificationResult struct {
	Result        bool
	FailureReason string
	// TrustConfigFault is set when verification failed because of this server's
	// TSA trust configuration rather than because of a fault in the attestation.
	// Callers persisting an attestation must not reject it on such a failure.
	TrustConfigFault bool
}

// verifyAttestationToStore checks the attestation signature before it is stored.
//
// When keyless signing is configured and verification is forced (the default),
// the attestation MUST be signed with a certificate issued by one of the
// configured certificate authorities to the organization that owns the run.
// Any other signing method is rejected, since the control plane has nothing to
// verify it against.
//
// When verification is not forced, an attestation that carries a certificate
// must still pass verification, but an attestation without verification
// material, for example signed with a cosign key or KMS, is accepted.
//
// When keyless signing is not configured there is nothing to verify against,
// and no check runs.
func (uc *WorkflowRunUseCase) verifyAttestationToStore(ctx context.Context, run *WorkflowRun, bundle []byte) error {
	if !uc.signingUseCase.KeylessEnabled() {
		return nil
	}

	// Bind the signing certificate to the organization that owns the run
	if run.Workflow == nil || run.Workflow.OrgID == uuid.Nil {
		return NewErrValidation(fmt.Errorf("attestation verification failed: workflow run %s has no organization", run.ID))
	}

	validation, err := uc.verifyRunBundle(ctx, bundle, verifier.WithExpectedOrganization(run.Workflow.OrgID.String()))
	if err != nil {
		// only returned when verification is not forced
		if errors.Is(err, verifier.ErrInvalidBundle) {
			uc.logger.Warnw("msg", "received an old attestation format, not a bundle: attestation verification skipped", "error", err)
			return nil
		}
		return err
	}

	if validation == nil || validation.Result {
		return nil
	}

	// A failure caused by our own TSA trust configuration — typically an
	// upstream authority that rotated its responder certificate ahead of the
	// chain we pin — must not discard the evidence. The signature has already
	// been verified against a trusted certificate issued to the organization,
	// and verification is recomputed on every read, so the result self-heals
	// once the configuration catches up.
	if validation.TrustConfigFault {
		uc.logger.Warnw("msg", "accepting attestation with an unverifiable timestamp, review the configured TSA certificate chains",
			"workflowRunID", run.ID.String(), "reason", validation.FailureReason)
		return nil
	}

	return NewErrValidation(fmt.Errorf("attestation verification failed: %s", validation.FailureReason))
}

// verifyRunBundle verifies a bundle and applies the enforcement policy.
// When verification is forced, a bundle that can't be verified is reported as a
// failed verification. Otherwise it is reported as not applicable (nil result),
// or as an ErrInvalidBundle error for data that is not a bundle.
func (uc *WorkflowRunUseCase) verifyRunBundle(ctx context.Context, bundle []byte, opts ...verifier.VerifyOption) (*VerificationResult, error) {
	vr, err := uc.verifyBundle(ctx, bundle, opts...)
	if !uc.signingUseCase.ForceVerification {
		return vr, err
	}

	switch {
	case errors.Is(err, verifier.ErrInvalidBundle):
		return &VerificationResult{FailureReason: fmt.Sprintf("the attestation is not a valid bundle: %s", err)}, nil
	case err == nil && vr == nil:
		return &VerificationResult{FailureReason: "the attestation has no verification material, it must be signed with the keyless signer of this instance"}, nil
	}

	return vr, err
}

func (uc *WorkflowRunUseCase) VerifyRun(ctx context.Context, run *WorkflowRun) (*VerificationResult, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.VerifyRun")
	defer span.End()

	// Without keyless signing there is nothing to verify against, and a run
	// that has no attestation yet has nothing to verify
	if !uc.signingUseCase.KeylessEnabled() || run.Attestation == nil {
		return nil, nil
	}

	if len(run.Attestation.Bundle) == 0 {
		if run.Attestation.Digest == "" || !uc.signingUseCase.ForceVerification {
			return nil, nil
		}
		// The run has an attestation, but its bundle could not be loaded, for
		// example because the CAS backend is unavailable
		return &VerificationResult{FailureReason: "the attestation bundle could not be retrieved"}, nil
	}

	// The organization binding is enforced at push time only. Stored runs
	// signed with certificates that do not carry the organization, for example
	// issued by an EJBCA profile that did not map it, must not turn into failures.
	return uc.verifyRunBundle(ctx, run.Attestation.Bundle)
}

func (uc *WorkflowRunUseCase) verifyBundle(ctx context.Context, bundle []byte, opts ...verifier.VerifyOption) (*VerificationResult, error) {
	tr, err := uc.signingUseCase.GetTrustedRoot(ctx)
	if err != nil {
		if IsErrNotImplemented(err) {
			// Verification cannot be done, skipping
			return nil, nil
		}
		return nil, fmt.Errorf("getting trusted root: %w", err)
	}
	verifierRoots, err := trustedRootBizToVerifier(tr)
	if err != nil {
		return nil, fmt.Errorf("parsing roots: %w", err)
	}
	err = verifier.VerifyBundle(ctx, bundle, verifierRoots, opts...)
	if err != nil {
		// if no verification material found, it's not verifiable
		if errors.Is(err, verifier.ErrMissingVerificationMaterial) {
			return nil, nil
		}

		if errors.Is(err, verifier.ErrInvalidBundle) {
			return nil, err
		}

		return &VerificationResult{
			Result:           false,
			FailureReason:    err.Error(),
			TrustConfigFault: verifier.IsTrustConfigError(err),
		}, nil
	}
	return &VerificationResult{Result: true}, nil
}

func trustedRootBizToVerifier(biztr *TrustedRoot) (*verifier.TrustedRoot, error) {
	tr := &verifier.TrustedRoot{Keys: make(map[string][]*x509.Certificate), TimestampAuthorities: make(map[string][]*x509.Certificate)}
	for k, v := range biztr.Keys {
		for _, c := range v {
			cert, err := cryptoutils.LoadCertificatesFromPEM(strings.NewReader(c))
			if err != nil {
				return nil, fmt.Errorf("loading certificate from PEM: %w", err)
			}
			tr.Keys[k] = append(tr.Keys[k], cert[0])
		}
	}
	for k, v := range biztr.TimestampAuthorities {
		for _, c := range v {
			cert, err := cryptoutils.LoadCertificatesFromPEM(strings.NewReader(c))
			if err != nil {
				return nil, fmt.Errorf("loading certificate from PEM: %w", err)
			}
			tr.TimestampAuthorities[k] = append(tr.TimestampAuthorities[k], cert[0])
		}
	}
	return tr, nil
}

// GetByDigestInOrg returns the workflow run identified by the given attestation digest, but only
// when it belongs to the provided organization. A run in another organization is reported as not
// found (identical to a nonexistent digest) so it does not leak cross-tenant existence.
func (uc *WorkflowRunUseCase) GetByDigestInOrg(ctx context.Context, orgID, digest string) (*WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunTracer, "WorkflowRunUseCase.GetByDigestInOrg")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	if _, err := v1.NewHash(digest); err != nil {
		return nil, NewErrValidation(fmt.Errorf("invalid digest format: %w", err))
	}

	wfrun, err := uc.wfRunRepo.FindByAttestationDigest(ctx, digest)
	if err != nil {
		return nil, fmt.Errorf("finding workflow run: %w", err)
	}

	if wfrun == nil || wfrun.Workflow.OrgID != orgUUID {
		return nil, NewErrNotFound("workflow run")
	}

	// if available, add attestation from attestation bundles
	if err = uc.addAttestationFromBundle(ctx, wfrun); err != nil {
		return nil, fmt.Errorf("retrieving attestation from bundle: %w", err)
	}

	return wfrun, nil
}

// addAttestationFromBundle resolves the attestation bundle using cache → DB → CAS fallback.
// Bundles are being migrated from the workflow run DB column into CAS; the layered resolution
// provides backward compatibility and prepares for dropping the DB column.
func (uc *WorkflowRunUseCase) addAttestationFromBundle(ctx context.Context, wfRun *WorkflowRun) error {
	if wfRun == nil || wfRun.State != string(WorkflowRunSuccess) {
		return nil
	}

	if wfRun.Attestation == nil || wfRun.Attestation.Digest == "" {
		return nil
	}

	digest := wfRun.Attestation.Digest

	// Layer 1: cache lookup by digest
	if uc.bundleCache != nil {
		cached, found, err := uc.bundleCache.Get(ctx, digest)
		if err != nil {
			uc.logger.Warnw("msg", "attestation bundle cache get error", "digest", digest, "error", err)
		}
		if found {
			return uc.applyBundle(wfRun, cached)
		}
	}

	// Layer 2: DB fallback
	bundleBytes, err := uc.wfRunRepo.GetBundle(ctx, wfRun.ID)
	if err != nil && !IsNotFound(err) {
		return fmt.Errorf("retrieving bundle from repo: %w", err)
	}

	if len(bundleBytes) > 0 {
		uc.cacheBundle(ctx, digest, bundleBytes)
		return uc.applyBundle(wfRun, bundleBytes)
	}

	// Layer 3: CAS download by digest
	bundleBytes, err = uc.downloadBundleFromCAS(ctx, digest, wfRun.Workflow.OrgID)
	if err != nil {
		uc.logger.Warnw("msg", "failed to download bundle from CAS", "digest", digest, "error", err)
		return nil
	}

	if len(bundleBytes) > 0 {
		uc.cacheBundle(ctx, digest, bundleBytes)
		return uc.applyBundle(wfRun, bundleBytes)
	}

	return nil
}

func (uc *WorkflowRunUseCase) applyBundle(wfRun *WorkflowRun, bundleBytes []byte) error {
	var bundle protobundle.Bundle
	if err := protojson.Unmarshal(bundleBytes, &bundle); err != nil {
		return fmt.Errorf("unmarshalling bundle: %w", err)
	}
	wfRun.Attestation.Envelope = attestation.DSSEEnvelopeFromBundle(&bundle)
	wfRun.Attestation.Bundle = bundleBytes
	return nil
}

func (uc *WorkflowRunUseCase) cacheBundle(ctx context.Context, digest string, data []byte) {
	if uc.bundleCache == nil {
		return
	}
	if err := uc.bundleCache.Set(ctx, digest, data); err != nil {
		uc.logger.Warnw("msg", "failed to cache attestation bundle", "digest", digest, "error", err)
	}
}

func (uc *WorkflowRunUseCase) downloadBundleFromCAS(ctx context.Context, digest string, orgID uuid.UUID) ([]byte, error) {
	if uc.casClient == nil || uc.casMappingUC == nil {
		return nil, nil
	}

	mapping, err := uc.casMappingUC.FindCASMappingForDownloadByOrg(ctx, digest, []uuid.UUID{orgID}, nil)
	if err != nil {
		return nil, fmt.Errorf("finding CAS mapping: %w", err)
	}
	if mapping == nil {
		return nil, nil
	}

	var buf bytes.Buffer
	if err := uc.casClient.Download(ctx, string(mapping.CASBackend.Provider), mapping.CASBackend.SecretName, mapping.CASBackend.OrganizationID, &buf, digest); err != nil {
		return nil, fmt.Errorf("downloading attestation bundle: %w", err)
	}

	return buf.Bytes(), nil
}

// Implements https://pkg.go.dev/entgo.io/ent/schema/field#EnumValues
func (WorkflowRunStatus) Values() (kinds []string) {
	for _, s := range []WorkflowRunStatus{
		WorkflowRunInitialized,
		WorkflowRunSuccess,
		WorkflowRunError,
		WorkflowRunExpired,
		WorkflowRunCancelled,
	} {
		kinds = append(kinds, string(s))
	}

	return
}
