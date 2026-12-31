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

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/cenkalti/backoff/v4"
	cpAPI "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/dispatcher"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/panicguard"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext/attjwtmiddleware"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/attestation"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/cache"
	"github.com/chainloop-dev/chainloop/pkg/credentials"
	errors "github.com/go-kratos/kratos/v2/errors"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

type AttestationService struct {
	cpAPI.UnimplementedAttestationServiceServer
	*service

	wrUseCase               *biz.WorkflowRunUseCase
	workflowUseCase         *biz.WorkflowUseCase
	workflowContractUseCase *biz.WorkflowContractUseCase
	casUC                   *biz.CASBackendUseCase
	credsReader             credentials.Reader
	integrationUseCase      *biz.IntegrationUseCase
	integrationDispatcher   *dispatcher.FanOutDispatcher
	casCredsUseCase         *biz.CASCredentialsUseCase
	attestationUseCase      *biz.AttestationUseCase
	casMappingUseCase       *biz.CASMappingUseCase
	referrerUseCase         *biz.ReferrerUseCase
	orgUseCase              *biz.OrganizationUseCase
	prometheusUseCase       *biz.PrometheusUseCase
	projectVersionUseCase   *biz.ProjectVersionUseCase
	projectUseCase          *biz.ProjectUseCase
	signingUseCase          *biz.SigningUseCase
	userUseCase             *biz.UserUseCase
	runEventUseCase         *biz.WorkflowRunEventUseCase
	bootstrapConfig         *conf.Bootstrap
	membershipsCache        cache.Cache[*entities.Membership]
}

type NewAttestationServiceOpts struct {
	WorkflowRunUC      *biz.WorkflowRunUseCase
	WorkflowUC         *biz.WorkflowUseCase
	WorkflowContractUC *biz.WorkflowContractUseCase
	OCIUC              *biz.CASBackendUseCase
	CredsReader        credentials.Reader
	IntegrationUseCase *biz.IntegrationUseCase
	CasCredsUseCase    *biz.CASCredentialsUseCase
	AttestationUC      *biz.AttestationUseCase
	FanoutDispatcher   *dispatcher.FanOutDispatcher
	CASMappingUseCase  *biz.CASMappingUseCase
	ReferrerUC         *biz.ReferrerUseCase
	OrgUC              *biz.OrganizationUseCase
	PromUC             *biz.PrometheusUseCase
	ProjectUC          *biz.ProjectUseCase
	ProjectVersionUC   *biz.ProjectVersionUseCase
	SigningUseCase     *biz.SigningUseCase
	UserUC             *biz.UserUseCase
	RunEventUC         *biz.WorkflowRunEventUseCase
	BootstrapConfig    *conf.Bootstrap
	MembershipsCache   cache.Cache[*entities.Membership]
	Opts               []NewOpt
}

func NewAttestationService(opts *NewAttestationServiceOpts) *AttestationService {
	return &AttestationService{
		service:                 newService(opts.Opts...),
		wrUseCase:               opts.WorkflowRunUC,
		workflowUseCase:         opts.WorkflowUC,
		workflowContractUseCase: opts.WorkflowContractUC,
		casUC:                   opts.OCIUC,
		credsReader:             opts.CredsReader,
		integrationUseCase:      opts.IntegrationUseCase,
		casCredsUseCase:         opts.CasCredsUseCase,
		integrationDispatcher:   opts.FanoutDispatcher,
		attestationUseCase:      opts.AttestationUC,
		casMappingUseCase:       opts.CASMappingUseCase,
		referrerUseCase:         opts.ReferrerUC,
		orgUseCase:              opts.OrgUC,
		prometheusUseCase:       opts.PromUC,
		projectUseCase:          opts.ProjectUC,
		projectVersionUseCase:   opts.ProjectVersionUC,
		signingUseCase:          opts.SigningUseCase,
		userUseCase:             opts.UserUC,
		runEventUseCase:         opts.RunEventUC,
		bootstrapConfig:         opts.BootstrapConfig,
		membershipsCache:        opts.MembershipsCache,
	}
}

func (s *AttestationService) GetContract(ctx context.Context, req *cpAPI.AttestationServiceGetContractRequest) (*cpAPI.AttestationServiceGetContractResponse, error) {
	robotAccount := usercontext.CurrentRobotAccount(ctx)
	if robotAccount == nil {
		return nil, errors.NotFound("not found", "neither robot account nor API token found")
	}

	if err := checkAuthRequirements(robotAccount, req.GetWorkflowName()); err != nil {
		return nil, err
	}

	wf, err := s.findWorkflowFromTokenOrNameOrRunID(ctx, robotAccount.OrgID, req.GetProjectName(), req.GetWorkflowName(), "")
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Apply RBAC on the project
	if _, err = s.userHasPermissionOnProject(ctx, robotAccount.OrgID, &cpAPI.IdentityReference{Name: &req.ProjectName}, authz.PolicyWorkflowRead); err != nil {
		return nil, err
	}

	// Find contract revision
	contractVersion, err := s.workflowContractUseCase.Describe(ctx, wf.OrgID.String(), wf.ContractID.String(), int(req.ContractRevision), biz.WithoutReferences())
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	} else if contractVersion == nil {
		return nil, errors.NotFound("not found", "contract not found")
	}

	// If contract is private, check we have permissions on the project
	scopedEntity := contractVersion.Contract.ScopedEntity
	if rbacEnabled(ctx) && contractVersion.Contract.IsProjectScoped() && scopedEntity.ID != wf.ProjectID {
		return nil, errors.NotFound("not found", "contract not found")
	}

	resp := &cpAPI.AttestationServiceGetContractResponse_Result{
		Workflow: bizWorkflowToPb(wf),
		Contract: bizWorkFlowContractVersionToPb(contractVersion.Version, contractVersion.Contract),
	}

	return &cpAPI.AttestationServiceGetContractResponse{Result: resp}, nil
}

func (s *AttestationService) Init(ctx context.Context, req *cpAPI.AttestationServiceInitRequest) (*cpAPI.AttestationServiceInitResponse, error) {
	robotAccount := usercontext.CurrentRobotAccount(ctx)
	if robotAccount == nil {
		return nil, errors.NotFound("not found", "neither robot account nor API token found")
	}

	org, err := s.orgUseCase.FindByID(ctx, robotAccount.OrgID)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	if err := checkAuthRequirements(robotAccount, req.GetWorkflowName()); err != nil {
		return nil, err
	}

	wf, err := s.findWorkflowFromTokenOrNameOrRunID(ctx, robotAccount.OrgID, req.GetProjectName(), req.GetWorkflowName(), "")
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Apply RBAC on the project
	if _, err = s.userHasPermissionOnProject(ctx, org.ID, &cpAPI.IdentityReference{Name: &req.ProjectName}, authz.PolicyWorkflowRunCreate); err != nil {
		return nil, err
	}

	// Find contract revision
	contractVersion, err := s.workflowContractUseCase.Describe(ctx, wf.OrgID.String(), wf.ContractID.String(), int(req.ContractRevision), biz.WithoutReferences())
	if err != nil || contractVersion == nil {
		return nil, errors.NotFound("not found", "contract not found")
	}

	// Find the default or fallback CAS backend to associate the workflow
	backend, err := s.casUC.FindDefaultOrFallbackBackend(ctx, robotAccount.OrgID)
	if err != nil {
		if biz.IsNotFound(err) {
			return nil, cpAPI.ErrorCasBackendErrorReasonRequired("no CAS backend configured for organization")
		} else if biz.IsErrValidation(err) {
			return nil, cpAPI.ErrorCasBackendErrorReasonInvalid("CAS backend is unreachable or misconfigured: %s", err.Error())
		}
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Create workflowRun
	opts := &biz.WorkflowRunCreateOpts{
		WorkflowID:             wf.ID.String(),
		ContractRevision:       contractVersion,
		RunnerRunURL:           req.GetJobUrl(),
		RunnerType:             req.GetRunner().String(),
		CASBackendID:           backend.ID,
		ProjectVersion:         req.GetProjectVersion(),
		UseLatestVersion:       req.GetUseLatestVersion(),
		RequireExistingVersion: req.GetRequireExistingVersion(),
		MarkAsLatest:           req.MarkAsLatest,
		BlockReleasedVersions:  org.BlockAttestationsOnReleasedVersions,
	}

	run, err := s.wrUseCase.Create(ctx, opts)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	wRun := bizWorkFlowRunToPb(run)
	wRun.Workflow = bizWorkflowToPb(wf)
	resp := &cpAPI.AttestationServiceInitResponse_Result{
		WorkflowRun:              wRun,
		Organization:             org.Name,
		BlockOnPolicyViolation:   org.BlockOnPolicyViolation,
		PoliciesAllowedHostnames: org.PoliciesAllowedHostnames,
		UiDashboardUrl:           s.bootstrapConfig.UiDashboardUrl,
		EnableAiAgentCollector:   org.EnableAIAgentCollector,
		SkipRunnerEnvVars:        org.SkipRunnerEnvVars,
	}

	resp.RedactedEnvVars, err = org.EnvVarRedaction.Names()
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	resp.SigningOptions = &cpAPI.AttestationServiceInitResponse_SigningOptions{}
	tsa := s.signingUseCase.GetCurrentTSA()
	if tsa != nil {
		resp.SigningOptions.TimestampAuthorityUrl = tsa.URL.String()
	}

	ca := s.signingUseCase.GetSigningCA()
	if ca != nil {
		// Return the name of the configured signing CA
		resp.SigningOptions.SigningCa = ca.GetName()
	}

	return &cpAPI.AttestationServiceInitResponse{Result: resp}, nil
}

func (s *AttestationService) Store(ctx context.Context, req *cpAPI.AttestationServiceStoreRequest) (*cpAPI.AttestationServiceStoreResponse, error) {
	robotAccount := usercontext.CurrentRobotAccount(ctx)
	if robotAccount == nil {
		return nil, errors.NotFound("not found", "robot account not found")
	}

	bundle := req.GetAttestationBundle()
	if bundle == nil {
		return nil, errors.BadRequest("input required", "attestation bundle is required")
	}

	// This will make sure the provided workflowRunID belongs to the org encoded in the robot account
	wf, err := s.findWorkflowFromTokenOrNameOrRunID(ctx, robotAccount.OrgID, "", "", req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Apply RBAC on the project
	if _, err = s.userHasPermissionOnProject(ctx, robotAccount.OrgID, &cpAPI.IdentityReference{Name: &wf.Project}, authz.PolicyWorkflowRunCreate); err != nil {
		return nil, err
	}

	wRun, err := s.wrUseCase.GetByIDInOrg(ctx, robotAccount.OrgID, req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	} else if wRun == nil {
		return nil, errors.NotFound("not found", "workflow run not found")
	}

	if len(wRun.CASBackends) == 0 {
		return nil, errors.NotFound("not found", "workflow run has no CAS backend")
	}

	digest, err := s.storeAttestation(ctx, bundle, robotAccount, wf, wRun, req.MarkVersionAsReleased)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &cpAPI.AttestationServiceStoreResponse{
		Result: &cpAPI.AttestationServiceStoreResponse_Result{Digest: digest.String()},
	}, nil
}

// casAttestationUploadMaxElapsedTime caps the total time spent retrying the
// CAS upload across both the sync (skipDbStorage) and async paths.
const casAttestationUploadMaxElapsedTime = 1 * time.Minute

// uploadAttestationToCASWithRetry uploads the attestation bundle to CAS with
// exponential backoff bounded by casAttestationUploadMaxElapsedTime. It is
// shared by the synchronous (skipDbStorage) and asynchronous paths.
func (s *AttestationService) uploadAttestationToCASWithRetry(ctx context.Context, bundle []byte, casBackend *biz.CASBackend, workflowRunID string, digest v1.Hash) error {
	b := backoff.NewExponentialBackOff()
	b.MaxElapsedTime = casAttestationUploadMaxElapsedTime

	upload := func() error {
		return s.attestationUseCase.UploadAttestationToCAS(ctx, bundle, casBackend, workflowRunID, digest)
	}
	notify := func(err error, next time.Duration) {
		s.log.Warnw("msg", "attestation upload to CAS failed, retrying", "digest", digest, "runID", workflowRunID, "retryIn", next, "error", err)
	}
	// The async path discards the result of handleUseCaseErr, and a client error
	// is not logged there, so the final failure is always logged here.
	giveUp := func(err error) {
		s.log.Warnw("msg", "attestation upload to CAS failed, not retrying", "digest", digest, "runID", workflowRunID, "error", err)
	}

	if err := retryCASUpload(ctx, b, upload, notify, giveUp); err != nil {
		return err
	}
	s.log.Infow("msg", "attestation uploaded to CAS", "digest", digest, "runID", workflowRunID)
	return nil
}

// retryCASUpload runs upload until it succeeds, b stops the retries, or ctx ends.
// A client error, such as the FailedPrecondition that the CAS gives when its
// storage refuses the credentials of the backend, fails again each time, so it
// is returned at once. notify gets each failed attempt that is retried, and
// giveUp gets the returned error once when the upload fails.
// When ctx ends first, the error wraps the error of ctx and the error of the last
// attempt, so that the report of the failure tells its cause.
func retryCASUpload(ctx context.Context, b backoff.BackOff, upload func() error, notify backoff.Notify, giveUp func(error)) error {
	err := retryCASUploadAttempts(ctx, b, upload, notify)
	if err != nil {
		giveUp(err)
	}

	return err
}

func retryCASUploadAttempts(ctx context.Context, b backoff.BackOff, upload func() error, notify backoff.Notify) error {
	var lastErr error
	err := backoff.RetryNotify(func() error {
		lastErr = upload()
		if _, ok := clientErrorStatus(lastErr); ok {
			return backoff.Permanent(lastErr)
		}

		return lastErr
	}, backoff.WithContext(b, ctx), notify)

	if ctxErr := ctx.Err(); err != nil && lastErr != nil && errors.Is(err, ctxErr) && !errors.Is(lastErr, ctxErr) {
		return fmt.Errorf("%w: last attempt: %w", ctxErr, lastErr)
	}

	return err
}

const (
	maxConcurrentReceiptChecks = 50
	// Below the default request timeout of 10s, so the client gets the storage error and can push again
	receiptCheckMaxElapsedTime = 8 * time.Second
)

// checkUploadReceipts fails when the project did not upload one of the artifacts, or when the
// storage can not tell.
func (s *AttestationService) checkUploadReceipts(ctx context.Context, refs []*biz.CASMappingLookupRef, projectID uuid.UUID, casBackend *biz.CASBackend) error {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(maxConcurrentReceiptChecks)

	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		if _, ok := seen[ref.Digest]; ok {
			continue
		}
		seen[ref.Digest] = struct{}{}

		g.Go(func() error {
			// A panic must fail the check, not the process
			err := fmt.Errorf("checking the upload of %q", ref.Name)
			panicguard.Recover(s.log, "cas-receipt-check", func() {
				err = s.checkUploadReceipt(ctx, ref, projectID, casBackend)
			})

			return err
		})
	}

	return g.Wait()
}

func (s *AttestationService) checkUploadReceipt(ctx context.Context, ref *biz.CASMappingLookupRef, projectID uuid.UUID, casBackend *biz.CASBackend) error {
	var found bool
	check := func() (err error) {
		found, err = s.attestationUseCase.HasUploadReceipt(ctx, string(casBackend.Provider), casBackend.SecretName, casBackend.OrganizationID, projectID, ref.Digest)
		return err
	}
	notify := func(err error, next time.Duration) {
		s.log.Warnw("msg", "upload receipt check failed, retrying", "digest", ref.Digest, "retryIn", next, "error", err)
	}

	b := backoff.NewExponentialBackOff()
	b.MaxElapsedTime = receiptCheckMaxElapsedTime
	if err := retryCASUploadAttempts(ctx, b, check, notify); err != nil {
		return fmt.Errorf("checking the upload of %q: %w", ref.Name, err)
	}

	if !found {
		s.log.Warnw("msg", "attestation rejected: artifact not uploaded by the project", "name", ref.Name, "digest", ref.Digest, "project", projectID)
		return biz.NewErrValidationStr(fmt.Sprintf("the project did not upload the file %q (%s). Add it to the attestation again", ref.Name, ref.Digest))
	}

	return nil
}

// storeAttestation stores and processes a Sigstore attestation bundle.
func (s *AttestationService) storeAttestation(ctx context.Context, bundle []byte, robotAccount *usercontext.RobotAccount, wf *biz.Workflow, wfRun *biz.WorkflowRun, markAsReleased *bool) (*v1.Hash, error) {
	workflowRunID := wfRun.ID.String()
	casBackend := wfRun.CASBackends[0]

	// extract structured envelope for integrations
	dsseEnv, err := attestation.DSSEEnvelopeFromBundleBytes(bundle)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Inline backends have no external CAS to fall back to, so the bundle
	// always stays in the DB regardless of the flag.
	skipDB := s.bootstrapConfig.GetAttestations().GetSkipDbStorage() && !casBackend.Inline

	if !casBackend.Inline && casBackend.ValidationStatus != biz.CASBackendValidationOK {
		if err = s.casUC.PerformValidation(ctx, casBackend.ID.String()); err != nil {
			return nil, cpAPI.ErrorCasBackendErrorReasonInvalid("your CAS backend can't be reached")
		}
	}

	// A client can list any digest, so each one is checked before anything is stored.
	// Only the references in this list get a CAS mapping below.
	var references []*biz.CASMappingLookupRef
	if !casBackend.Inline {
		references, err = s.casMappingUseCase.LookupDigestsInAttestation(dsseEnv)
		if err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		if err := s.checkUploadReceipts(ctx, references, wf.ProjectID, casBackend); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
	}

	var digest *v1.Hash
	if skipDB {
		digestHash, _, hashErr := v1.SHA256(bytes.NewReader(bundle))
		if hashErr != nil {
			return nil, handleUseCaseErr(ctx, hashErr, s.log)
		}

		// On this path the bundle reaches CAS before SaveAttestation gets to
		// validate it, so the contract and the env var redaction are checked up
		// front. Otherwise a rejected attestation would still have left a blob
		// behind in the CAS backend.
		if err = s.wrUseCase.ValidateAttestationContract(ctx, workflowRunID, bundle); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		if err = s.uploadAttestationToCASWithRetry(ctx, bundle, casBackend, workflowRunID, digestHash); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		digest, err = s.wrUseCase.SaveAttestation(ctx, workflowRunID, bundle, biz.WithSkipBundlePersistence())
		if err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
	} else {
		digest, err = s.wrUseCase.SaveAttestation(ctx, workflowRunID, bundle)
		if err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		if !casBackend.Inline {
			// Detach from the request context so the upload survives request completion.
			dgst := *digest
			panicguard.Go(s.log, "attestation-cas-upload", func() {
				if err := s.uploadAttestationToCASWithRetry(context.Background(), bundle, casBackend, workflowRunID, dgst); err != nil {
					_ = handleUseCaseErr(ctx, err, s.log)
				}
			})
		}
	}

	// Store the exploded attestation referrer information in the DB
	if err := s.referrerUseCase.ExtractAndPersist(ctx, dsseEnv, *digest, wf.ID.String()); err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	if !casBackend.Inline {
		// Store the mappings in the DB. The attestation needs no receipt, the control plane uploads it.
		references = append(references, &biz.CASMappingLookupRef{Name: "attestation", Digest: digest.String()})
		digests := make([]string, 0, len(references))
		for _, ref := range references {
			s.log.Infow("msg", "creating CAS mapping", "name", ref.Name, "digest", ref.Digest, "project", wf.ProjectID.String(), "workflowRun", workflowRunID, "casBackend", casBackend.ID.String())
			digests = append(digests, ref.Digest)
		}

		if err := s.casMappingUseCase.CreateBulk(ctx, digests, casBackend.ID.String(), &biz.CASMappingCreateOpts{
			WorkflowRunID: &wfRun.ID,
			ProjectID:     &wf.ProjectID,
		}); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
	}

	// Run integrations dispatcher
	panicguard.Go(s.log, "integration-dispatcher", func() {
		if err := s.integrationDispatcher.Run(context.TODO(), &dispatcher.RunOpts{
			Envelope: dsseEnv, OrgID: robotAccount.OrgID, WorkflowID: wf.ID.String(),
			WorkflowRunID: workflowRunID,
		}); err != nil {
			_ = handleUseCaseErr(ctx, err, s.log)
		}
	})

	// promote release if the workflowRun is successful
	if markAsReleased != nil && *markAsReleased {
		// Update the project version to mark it as a release
		if _, err := s.projectVersionUseCase.UpdateReleaseStatus(ctx, wfRun.ProjectVersion.ID.String(), true); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
	}

	if err := s.wrUseCase.MarkAsFinished(ctx, workflowRunID, biz.WorkflowRunSuccess, ""); err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Record the attestation in the prometheus registry
	_ = s.prometheusUseCase.ObserveAttestationIfNeeded(ctx, wfRun, biz.WorkflowRunSuccess)

	return digest, nil
}

func (s *AttestationService) Cancel(ctx context.Context, req *cpAPI.AttestationServiceCancelRequest) (*cpAPI.AttestationServiceCancelResponse, error) {
	robotAccount := usercontext.CurrentRobotAccount(ctx)
	if robotAccount == nil {
		return nil, errors.NotFound("not found", "robot account not found")
	}

	// This will make sure the provided workflowRunID belongs to the org encoded in the robot account
	wf, err := s.findWorkflowFromTokenOrNameOrRunID(ctx, robotAccount.OrgID, "", "", req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Apply RBAC on the project
	if _, err = s.userHasPermissionOnProject(ctx, robotAccount.OrgID, &cpAPI.IdentityReference{Name: &wf.Project}, authz.PolicyWorkflowRunUpdate); err != nil {
		return nil, err
	}

	var status biz.WorkflowRunStatus
	switch req.Trigger {
	case cpAPI.AttestationServiceCancelRequest_TRIGGER_TYPE_FAILURE:
		status = biz.WorkflowRunError
	case cpAPI.AttestationServiceCancelRequest_TRIGGER_TYPE_CANCELLATION:
		status = biz.WorkflowRunCancelled
	default:
		return nil, fmt.Errorf("invalid trigger %s", req.Trigger)
	}

	if err := s.wrUseCase.MarkAsFinished(ctx, req.WorkflowRunId, status, req.Reason); err != nil {
		return nil, err
	}

	wRun, err := s.wrUseCase.GetByIDInOrg(ctx, robotAccount.OrgID, req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	} else if wRun == nil {
		return nil, errors.NotFound("not found", "workflow run not found")
	}

	// Record the attestation in the prometheus registry
	_ = s.prometheusUseCase.ObserveAttestationIfNeeded(ctx, wRun, status)

	return &cpAPI.AttestationServiceCancelResponse{}, nil
}

// RecordEvent records a progress event on a run in progress. It applies the same checks as Store.
func (s *AttestationService) RecordEvent(ctx context.Context, req *cpAPI.AttestationServiceRecordEventRequest) (*cpAPI.AttestationServiceRecordEventResponse, error) {
	robotAccount := usercontext.CurrentRobotAccount(ctx)
	if robotAccount == nil {
		return nil, errors.NotFound("not found", "robot account not found")
	}

	// This will make sure the provided workflowRunID belongs to the org encoded in the robot account
	wf, err := s.findWorkflowFromTokenOrNameOrRunID(ctx, robotAccount.OrgID, "", "", req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Apply RBAC on the project
	if _, err = s.userHasPermissionOnProject(ctx, robotAccount.OrgID, &cpAPI.IdentityReference{Name: &wf.Project}, authz.PolicyWorkflowRunCreate); err != nil {
		return nil, err
	}

	wRun, err := s.wrUseCase.GetByIDInOrg(ctx, robotAccount.OrgID, req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	} else if wRun == nil {
		return nil, errors.NotFound("not found", "workflow run not found")
	}

	event, err := pbWorkflowRunEventToBiz(req.GetEvent())
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	if _, err := s.runEventUseCase.Record(ctx, wRun.ID.String(), event); err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &cpAPI.AttestationServiceRecordEventResponse{}, nil
}

// There is another endpoint to get credentials via casCredentialsService.Get
// This one is kept since it leverages robot-accounts in the context of a workflow
func (s *AttestationService) GetUploadCreds(ctx context.Context, req *cpAPI.AttestationServiceGetUploadCredsRequest) (*cpAPI.AttestationServiceGetUploadCredsResponse, error) {
	robotAccount := usercontext.CurrentRobotAccount(ctx)
	if robotAccount == nil {
		return nil, errors.NotFound("not found", "robot account not found")
	}

	// Find the CAS backend associated with this workflowRun, that's the one that will be used to upload the materials
	// NOTE: currently we only support one backend per workflowRun but this will change in the future
	// This is the new mode, where the CAS backend ref is stored in the workflow run since initialization
	wRun, err := s.wrUseCase.GetByIDInOrg(ctx, robotAccount.OrgID, req.WorkflowRunId)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	} else if wRun == nil {
		return nil, errors.NotFound("not found", "workflow run not found")
	}

	// Workflow-scoped API tokens and legacy robot accounts may only get credentials for runs of
	// their own workflow.
	if err := checkCallerWorkflowScope(ctx, wRun.Workflow); err != nil {
		return nil, err
	}

	// Apply RBAC on the project
	if _, err = s.userHasPermissionOnProject(ctx, robotAccount.OrgID, &cpAPI.IdentityReference{Name: &wRun.Workflow.Project}, authz.PolicyWorkflowRunCreate); err != nil {
		return nil, err
	}

	if len(wRun.CASBackends) == 0 {
		return nil, errors.NotFound("not found", "workflow run has no CAS backend")
	}

	backend := wRun.CASBackends[0]

	// Check the validation status of the backend. The backend might be different from the one configured as default
	if backend.ValidationStatus != biz.CASBackendValidationOK {
		// Try to re-validate the backend; if it still fails, return an error
		// Ccontinue if validation succeeded
		if err = s.casUC.PerformValidation(ctx, backend.ID.String()); err != nil {
			return nil, cpAPI.ErrorCasBackendErrorReasonInvalid("your CAS backend can't be reached")
		}
	}

	s.log.Infow("msg", "generating upload credentials for CAS backend", "ID", wRun.CASBackends[0].ID, "name", wRun.CASBackends[0].Location, "workflowRun", req.WorkflowRunId)

	// Return the backend information and associated credentials (if applicable)
	resp := &cpAPI.AttestationServiceGetUploadCredsResponse_Result{Backend: bizCASBackendToPb(backend)}
	if backend.SecretName != "" {
		ref := &biz.CASCredsOpts{
			BackendType: string(backend.Provider), SecretPath: backend.SecretName, Role: casJWT.Uploader, MaxBytes: backend.Limits.MaxBytes, OrgID: backend.OrganizationID,
			// The project of the run, not one that the client sends: the push looks for its upload receipts
			ProjectID:      wRun.Workflow.ProjectID,
			SourceInternal: resolveSourceInternal(req.GetSourceInternal(), entities.CurrentAPIToken(ctx)),
		}
		t, err := s.casCredsUseCase.GenerateTemporaryCredentials(ref)
		if err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		resp.Token = t
	}

	return &cpAPI.AttestationServiceGetUploadCredsResponse{Result: resp}, nil
}

func (s *AttestationService) GetPolicy(ctx context.Context, req *cpAPI.AttestationServiceGetPolicyRequest) (*cpAPI.AttestationServiceGetPolicyResponse, error) {
	token, ok := attjwtmiddleware.FromJWTAuthContext(ctx)
	if !ok {
		return nil, errors.Forbidden("forbidden", "token not found")
	}

	org, err := requireCurrentOrg(ctx)
	if err != nil {
		return nil, errors.Forbidden("forbidden", "organization not found")
	}

	remotePolicy, err := s.workflowContractUseCase.GetPolicy(ctx, req.GetProvider(), req.GetPolicyName(), req.GetOrgName(), org.Name, token.Token)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &cpAPI.AttestationServiceGetPolicyResponse{Policy: remotePolicy.Policy, Reference: &cpAPI.RemotePolicyReference{
		Url:    remotePolicy.ProviderRef.URL,
		Digest: remotePolicy.ProviderRef.Digest,
	}}, nil
}

func (s *AttestationService) GetPolicyGroup(ctx context.Context, req *cpAPI.AttestationServiceGetPolicyGroupRequest) (*cpAPI.AttestationServiceGetPolicyGroupResponse, error) {
	token, ok := attjwtmiddleware.FromJWTAuthContext(ctx)
	if !ok {
		return nil, errors.Forbidden("forbidden", "token not found")
	}

	org, err := requireCurrentOrg(ctx)
	if err != nil {
		return nil, errors.Forbidden("forbidden", "organization not found")
	}

	remoteGroup, err := s.workflowContractUseCase.GetPolicyGroup(ctx, req.GetProvider(), req.GetGroupName(), req.GetOrgName(), org.Name, token.Token)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &cpAPI.AttestationServiceGetPolicyGroupResponse{Group: remoteGroup.PolicyGroup, Reference: &cpAPI.RemotePolicyReference{
		Url:    remoteGroup.ProviderRef.URL,
		Digest: remoteGroup.ProviderRef.Digest,
	}}, nil
}

func bizAttestationToPb(att *biz.Attestation, predicate chainloop.NormalizablePredicate) (*cpAPI.AttestationItem, error) {
	if att == nil || att.Envelope == nil {
		return nil, nil
	}

	encodedAttestation, err := json.Marshal(att.Envelope)
	if err != nil {
		return nil, err
	}

	materials, err := extractMaterials(predicate.GetMaterials())
	if err != nil {
		return nil, fmt.Errorf("error extracting materials from attestation: %w", err)
	}

	policyEvaluationStatus := predicate.GetPolicyEvaluationStatus()
	summary := chainloop.DerivePolicyStatusSummary(policyEvaluationStatus)

	return &cpAPI.AttestationItem{
		Envelope:           encodedAttestation,
		EnvVars:            extractEnvVariables(predicate.GetEnvVars()),
		DigestInCasBackend: att.Digest,
		Materials:          materials,
		Annotations:        predicate.GetAnnotations(),
		PolicyEvaluations:  extractPolicyEvaluations(predicate.GetPolicyEvaluations()),
		PolicyEvaluationStatus: &cpAPI.AttestationItem_PolicyEvaluationStatus{
			Strategy:           string(policyEvaluationStatus.Strategy),
			Bypassed:           policyEvaluationStatus.Bypassed,
			Blocked:            policyEvaluationStatus.Blocked,
			HasViolations:      policyEvaluationStatus.HasViolations,
			HasGatedViolations: policyEvaluationStatus.HasGatedViolations,
			EvaluationsCount:   int32(policyEvaluationStatus.EvaluationsCount),
			ViolationsCount:    int32(policyEvaluationStatus.ViolationsCount),
			Summary:            bizPolicyStatusSummaryToPb(&summary),
		},
		Bundle: att.Bundle,
	}, nil
}

// extract policy evaluations in form of a Go map of arrays, into a map of protobuf messages
// (needed to be added to the response message)
func extractPolicyEvaluations(in map[string][]*chainloop.PolicyEvaluation) map[string]*cpAPI.PolicyEvaluations {
	res := make(map[string]*cpAPI.PolicyEvaluations)
	for k, v := range in {
		evaluations := make([]*cpAPI.PolicyEvaluation, 0, len(v))
		for _, ev := range v {
			violations := make([]*cpAPI.PolicyViolation, 0, len(ev.Violations))
			for _, vi := range ev.Violations {
				out := &cpAPI.PolicyViolation{
					Subject:  vi.Subject,
					Message:  vi.Message,
					Suppress: vi.Suppress,
				}
				switch {
				case vi.Vulnerability != nil:
					out.Finding = &cpAPI.PolicyViolation_Vulnerability{Vulnerability: vi.Vulnerability}
				case vi.Sast != nil:
					out.Finding = &cpAPI.PolicyViolation_Sast{Sast: vi.Sast}
				case vi.LicenseViolation != nil:
					out.Finding = &cpAPI.PolicyViolation_LicenseViolation{LicenseViolation: vi.LicenseViolation}
				}
				violations = append(violations, out)
			}

			eval := &cpAPI.PolicyEvaluation{
				Name:         ev.Name,
				MaterialName: ev.MaterialName,
				Body:         ev.Body,
				Sources:      ev.Sources,
				Annotations:  ev.Annotations,
				Description:  ev.Description,
				With:         ev.With,
				Type:         ev.Type,
				Violations:   violations,
				Skipped:      ev.Skipped,
				SkipReasons:  ev.SkipReasons,
				Requirements: ev.Requirements,
				Gate:         ev.Gate,
			}

			if ev.PolicyReference != nil {
				r := ev.PolicyReference
				orgName, _ := r.GetAnnotations().AsMap()["organization"].(string)
				eval.PolicyReference = &cpAPI.PolicyReference{
					Name:         r.Name,
					Digest:       r.Digest,
					Organization: orgName,
					Uri:          r.Uri,
				}
			}
			if ev.GroupReference != nil {
				orgName, _ := ev.GroupReference.GetAnnotations().AsMap()["organization"].(string)
				eval.GroupReference = &cpAPI.PolicyReference{
					Name:         ev.GroupReference.Name,
					Digest:       ev.GroupReference.Digest,
					Organization: orgName,
					Uri:          ev.GroupReference.Uri,
				}
			}

			evaluations = append(evaluations, eval)
		}

		res[k] = &cpAPI.PolicyEvaluations{
			Evaluations: evaluations,
		}
	}

	return res
}

func extractEnvVariables(in map[string]string) []*cpAPI.AttestationItem_EnvVariable {
	res := make([]*cpAPI.AttestationItem_EnvVariable, 0, len(in))
	for k, v := range in {
		res = append(res, &cpAPI.AttestationItem_EnvVariable{Name: k, Value: v})
	}

	// Sort result
	sort.Slice(res, func(i, j int) bool {
		return res[i].Name < res[j].Name
	})

	return res
}

func extractMaterials(in []*chainloop.NormalizedMaterial) ([]*cpAPI.AttestationItem_Material, error) {
	res := make([]*cpAPI.AttestationItem_Material, 0, len(in))
	for _, m := range in {
		materialItem := &cpAPI.AttestationItem_Material{
			Name:           m.Name,
			Type:           m.Type,
			Filename:       m.Filename,
			Annotations:    m.Annotations,
			RawValue:       m.Value,
			UploadedToCas:  m.UploadedToCAS,
			EmbeddedInline: m.EmbeddedInline,
			Tag:            m.Tag,
		}

		// Deprecated: maintained for backward compatibility with older CLI versions
		// that read the string value field. Only populated when content is valid UTF-8.
		if utf8.Valid(m.Value) {
			materialItem.Value = string(m.Value) //nolint:staticcheck // deprecated field populated for backward compatibility
		}

		if m.Hash != nil {
			materialItem.Hash = m.Hash.String()
		}

		res = append(res, materialItem)
	}

	return res, nil
}

func (s *AttestationService) findWorkflowFromTokenOrNameOrRunID(ctx context.Context, orgID string, projectName, workflowName, runID string) (*biz.Workflow, error) {
	if orgID == "" {
		return nil, biz.NewErrValidationStr("orgID must be provided")
	}

	var wf *biz.Workflow
	switch {
	case workflowName != "":
		w, err := s.workflowUseCase.FindByNameInOrg(ctx, orgID, projectName, workflowName)
		if err != nil {
			return nil, err
		}
		wf = w
	case runID != "":
		run, err := s.wrUseCase.GetByIDInOrg(ctx, orgID, runID)
		if err != nil {
			return nil, fmt.Errorf("error retrieving the workflow run: %w", err)
		}
		wf = run.Workflow
	default:
		return nil, biz.NewErrValidationStr("workflowName or workflowRunId must be provided")
	}

	if err := checkCallerWorkflowScope(ctx, wf); err != nil {
		return nil, err
	}

	return wf, nil
}

// checkCallerWorkflowScope rejects callers pinned to a different workflow than wf. Every
// AttestationService handler that resolves a workflow from the request must call it, because the
// attestation endpoints skip the authz middleware and project-level RBAC can't tell apart two
// workflows of the same project.
func checkCallerWorkflowScope(ctx context.Context, wf *biz.Workflow) error {
	// Workflow-scoped API tokens may only operate on their own workflow.
	if apiToken := entities.CurrentAPIToken(ctx); apiToken != nil && apiToken.WorkflowID != nil {
		if wf.ID != *apiToken.WorkflowID {
			return errors.Forbidden("forbidden", "API token is scoped to a different workflow")
		}
	}

	// Legacy robot accounts are pinned to a single workflow, so they may only operate on that one.
	// The API-token and federated middlewares reuse the same carrier with an empty WorkflowID, so
	// only a populated one identifies a robot account and constrains the caller.
	if robotAccount := usercontext.CurrentRobotAccount(ctx); robotAccount != nil && robotAccount.WorkflowID != "" {
		if wf.ID.String() != robotAccount.WorkflowID {
			return errRobotAccountOtherWorkflow()
		}
	}

	return nil
}

func errRobotAccountOtherWorkflow() error {
	return errors.Forbidden("forbidden", "robot account is scoped to a different workflow")
}

func checkAuthRequirements(attToken *usercontext.RobotAccount, workflowName string) error {
	if attToken == nil {
		return errors.Forbidden("forbidden", "authentication not found")
	}

	// For API tokens we do not support explicit workflowName. It is inside the token
	if attToken.ProviderKey == attjwtmiddleware.APITokenProviderKey && workflowName == "" {
		return errors.BadRequest("bad request", "when using an API Token, workflow name is required as parameter")
	}

	return nil
}

func (s *AttestationService) FindOrCreateWorkflow(ctx context.Context, req *cpAPI.FindOrCreateWorkflowRequest) (*cpAPI.FindOrCreateWorkflowResponse, error) {
	apiToken := usercontext.CurrentRobotAccount(ctx)
	if apiToken == nil {
		return nil, errors.NotFound("not found", "neither robot account nor API token found")
	}

	// Workflow-scoped API tokens may only target their own workflow.
	if token := entities.CurrentAPIToken(ctx); token != nil && token.WorkflowName != nil && *token.WorkflowName != req.GetWorkflowName() {
		return nil, errors.Forbidden("forbidden", "API token is workflow-scoped and cannot create or look up other workflows")
	}

	// Legacy robot accounts are pinned to an existing workflow: they may only look it up or update
	// its contract, never reach or create another one.
	if apiToken.WorkflowID != "" {
		wf, err := s.workflowUseCase.FindByNameInOrg(ctx, apiToken.OrgID, req.GetProjectName(), req.GetWorkflowName())
		if err != nil {
			if biz.IsNotFound(err) {
				return nil, errRobotAccountOtherWorkflow()
			}
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		if err := checkCallerWorkflowScope(ctx, wf); err != nil {
			return nil, err
		}
	}

	// try to load project and apply RBAC if needed
	if _, err := s.userHasPermissionOnProject(ctx, apiToken.OrgID, &cpAPI.IdentityReference{Name: &req.ProjectName}, authz.PolicyWorkflowCreate); err != nil {
		// if the project is not found, check if user can create projects
		if !errors.IsNotFound(err) {
			return nil, err
		}

		if err = s.userCanCreateProject(ctx); err != nil {
			return nil, err
		}
	}

	// Check if the workflow already exists, if it does we might just need to update the contract
	wf, err := s.workflowUseCase.FindByNameInOrg(ctx, apiToken.OrgID, req.GetProjectName(), req.GetWorkflowName())
	if err != nil && !biz.IsNotFound(err) {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	if req.GetContractBytes() != nil {
		// Updating the contract of an existing workflow needs the same access to the contract as
		// WorkflowContractService/Update. This endpoint is skipped by the authz middleware, and a
		// caller confined to projects must not rewrite an organization-level contract (SEC-612).
		if wf != nil {
			contract, err := s.workflowContractUseCase.FindByNameInOrg(ctx, apiToken.OrgID, wf.ContractName, biz.WithoutReferences())
			if err != nil {
				return nil, handleUseCaseErr(ctx, err, s.log)
			} else if contract == nil {
				return nil, errors.NotFound("not found", "contract not found")
			}

			if err := s.checkContractAccess(ctx, contract, authz.PolicyWorkflowContractUpdate, false); err != nil {
				return nil, err
			}
		}

		// we need this token to forward it to the provider service next
		token, err := entities.GetRawToken(ctx)
		if err != nil {
			return nil, err
		}

		if err = s.workflowContractUseCase.ValidateContractPolicies(ctx, req.GetContractBytes(), token, nil, nil, nil); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
	}

	if wf != nil {
		// We might need to update the contract
		if req.GetContractBytes() != nil {
			if _, err := s.workflowContractUseCase.Update(ctx, apiToken.OrgID, wf.ContractName, &biz.WorkflowContractUpdateOpts{
				RawSchema: req.GetContractBytes(),
			}); err != nil {
				return nil, handleUseCaseErr(ctx, err, s.log)
			}
			// Check if the contract name the user wants to use is the same as the one in the workflow
		} else if req.GetContractName() != "" && req.GetContractName() != wf.ContractName {
			return nil, errors.BadRequest("bad request", "you can't change to another contract during the attestation process, please update the workflow")
		}

		return &cpAPI.FindOrCreateWorkflowResponse{Result: bizWorkflowToPb(wf)}, nil
	}

	// Get organization
	org, err := s.orgUseCase.FindByID(ctx, apiToken.OrgID)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// the workflow does not exist, let's create it alongside its project and contract
	createOpts := &biz.WorkflowCreateOpts{
		OrgID:                               apiToken.OrgID,
		Name:                                req.GetWorkflowName(),
		Project:                             req.GetProjectName(),
		ContractName:                        req.GetContractName(),
		ContractBytes:                       req.GetContractBytes(),
		ImplicitCreation:                    true, // Mark as implicit creation from attestation init
		OrgRestrictContractCreationToAdmins: org.RestrictContractCreationToOrgAdmins,
	}

	// set project owner if RBAC is enabled
	user := entities.CurrentUser(ctx)
	if user != nil {
		userID, err := uuid.Parse(user.ID)
		if err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
		createOpts.Owner = &userID

		// Check if user is an org admin
		createOpts.UserIsOrgAdmin = isUserOrgAdmin(ctx)
	}

	wf, err = s.workflowUseCase.Create(ctx, createOpts)
	if err != nil {
		if errors.Is(err, biz.ErrImplicitWorkflowCreationDisabled) {
			return nil, errors.Forbidden("forbidden", "creating workflows during the attestation process is disabled for this organization. Please create them in advance or contact your administrator")
		}

		return nil, handleUseCaseErr(ctx, fmt.Errorf("failed to initialize the attestation: %w", err), s.log)
	}

	// reset RBAC cache, since we might have created a new project
	if s.membershipsCache != nil {
		_ = s.membershipsCache.Purge(ctx)
	}

	return &cpAPI.FindOrCreateWorkflowResponse{Result: bizWorkflowToPb(wf)}, nil
}
