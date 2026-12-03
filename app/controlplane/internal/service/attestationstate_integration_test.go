//
// Copyright 2026 The Chainloop Authors.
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
	"context"
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext/attjwtmiddleware"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	attestationpb "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/oci"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

// Regression tests for SEC-3114: a credential pinned to one workflow must not reach a run that
// belongs to another workflow in the same project, through the run-ID based attestation RPCs.
// Both workflows share the project, so the project-level RBAC check alone does not stop the caller.
type runWorkflowScopeIntegrationSuite struct {
	testhelpers.UseCasesEachTestSuite
	org                  *biz.Organization
	workflowA, workflowB *biz.Workflow
	runA, runB           *biz.WorkflowRun
	workflowToken        *biz.APIToken
	orgToken             *biz.APIToken
	stateSvc             *AttestationStateService
	attSvc               *AttestationService
}

func (s *runWorkflowScopeIntegrationSuite) SetupTest() {
	credsWriter := creds.NewReaderWriter(s.T())
	credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, mock.Anything).Return("stored-OCI-secret", nil)

	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(credsWriter))

	ctx := context.Background()
	var err error

	s.org, err = s.Organization.Create(ctx, "run-workflow-scope-org")
	s.Require().NoError(err)

	project, err := s.Project.Create(ctx, s.org.ID, "shared-project")
	s.Require().NoError(err)

	// Two workflows in the same project.
	s.workflowA, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "pinned-workflow", OrgID: s.org.ID, Project: project.Name})
	s.Require().NoError(err)
	s.workflowB, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "sibling-workflow", OrgID: s.org.ID, Project: project.Name})
	s.Require().NoError(err)

	backend, err := s.CASBackend.Create(ctx, s.org.ID, "backend", "my-location", "", oci.ProviderID, nil, true, false, nil)
	s.Require().NoError(err)

	s.runA = s.createRun(s.workflowA, backend.ID)
	s.runB = s.createRun(s.workflowB, backend.ID)

	s.workflowToken, err = s.APIToken.Create(ctx, "token-pinned-workflow", nil, nil, &s.org.ID, biz.APITokenWithProject(project), biz.APITokenWithWorkflow(s.workflowA))
	s.Require().NoError(err)
	s.orgToken, err = s.APIToken.Create(ctx, "token-org", nil, nil, &s.org.ID)
	s.Require().NoError(err)

	authzUC := biz.NewAuthzUseCase(&biz.AuthzUseCaseConfig{
		CasbinEnforcer: s.Enforcer,
		APITokenRepo:   s.Repos.APITokenRepo,
		Logger:         s.L,
	})
	opts := []NewOpt{WithProjectUseCase(s.Project), WithEnforcer(authzUC)}

	s.stateSvc = NewAttestationStateService(&NewAttestationStateServiceOpt{
		AttestationStateUseCase: s.AttestationState,
		WorkflowRunUseCase:      s.WorkflowRun,
		Opts:                    opts,
	})

	s.attSvc = NewAttestationService(&NewAttestationServiceOpts{
		WorkflowRunUC: s.WorkflowRun,
		WorkflowUC:    s.Workflow,
		OrgUC:         s.Organization,
		ProjectUC:     s.Project,
		Opts:          opts,
	})
}

func (s *runWorkflowScopeIntegrationSuite) createRun(wf *biz.Workflow, backendID uuid.UUID) *biz.WorkflowRun {
	ctx := context.Background()
	contract, err := s.WorkflowContract.Describe(ctx, s.org.ID, wf.ContractID.String(), 0)
	s.Require().NoError(err)

	run, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
		WorkflowID: wf.ID.String(), ContractRevision: contract, CASBackendID: backendID,
	})
	s.Require().NoError(err)

	return run
}

type runCall struct {
	name string
	fn   func(ctx context.Context, runID string) error
	// denyOnly marks a call that is checked only for denial, because its success path needs
	// collaborators this suite does not set up.
	denyOnly bool
}

// calls lists the run-ID based RPCs, in an order that works on a run with no state yet: Read
// needs a prior Save, and Reset removes what Save wrote.
func (s *runWorkflowScopeIntegrationSuite) calls() []runCall {
	state := &attestationpb.CraftingState{Attestation: &attestationpb.Attestation{Annotations: map[string]string{"key": "value"}}}

	return []runCall{
		{name: "AttestationState.Save", fn: func(ctx context.Context, runID string) error {
			_, err := s.stateSvc.Save(ctx, &pb.AttestationStateServiceSaveRequest{WorkflowRunId: runID, AttestationState: state})
			return err
		}},
		{name: "AttestationState.Initialized", fn: func(ctx context.Context, runID string) error {
			_, err := s.stateSvc.Initialized(ctx, &pb.AttestationStateServiceInitializedRequest{WorkflowRunId: runID})
			return err
		}},
		{name: "AttestationState.Read", fn: func(ctx context.Context, runID string) error {
			_, err := s.stateSvc.Read(ctx, &pb.AttestationStateServiceReadRequest{WorkflowRunId: runID})
			return err
		}},
		{name: "AttestationState.Reset", fn: func(ctx context.Context, runID string) error {
			_, err := s.stateSvc.Reset(ctx, &pb.AttestationStateServiceResetRequest{WorkflowRunId: runID})
			return err
		}},
		{name: "Attestation.GetUploadCreds", denyOnly: true, fn: func(ctx context.Context, runID string) error {
			_, err := s.attSvc.GetUploadCreds(ctx, &pb.AttestationServiceGetUploadCredsRequest{WorkflowRunId: runID})
			return err
		}},
	}
}

func (s *runWorkflowScopeIntegrationSuite) TestWorkflowScope() {
	testCases := []struct {
		name          string
		ctx           context.Context
		run           *biz.WorkflowRun
		wantForbidden bool
	}{
		{
			name:          "workflow-scoped API token cannot reach another workflow's run",
			ctx:           s.ctxForAPIToken(s.workflowToken),
			run:           s.runB,
			wantForbidden: true,
		},
		{
			name: "workflow-scoped API token reaches its own workflow's run",
			ctx:  s.ctxForAPIToken(s.workflowToken),
			run:  s.runA,
		},
		{
			name: "org-scoped API token reaches any run in the organization",
			ctx:  s.ctxForAPIToken(s.orgToken),
			run:  s.runB,
		},
		{
			name:          "legacy robot account cannot reach another workflow's run",
			ctx:           s.ctxForRobotAccount(s.workflowA),
			run:           s.runB,
			wantForbidden: true,
		},
		{
			name: "legacy robot account reaches its own workflow's run",
			ctx:  s.ctxForRobotAccount(s.workflowA),
			run:  s.runA,
		},
	}

	for _, tc := range testCases {
		for _, call := range s.calls() {
			if call.denyOnly && !tc.wantForbidden {
				continue
			}

			s.Run(tc.name+"/"+call.name, func() {
				err := call.fn(tc.ctx, tc.run.ID.String())
				if tc.wantForbidden {
					s.Require().Error(err)
					s.True(kerrors.IsForbidden(err), "expected forbidden, got %v", err)
					// Denied by the workflow check, not by a later step such as decryption.
					s.Contains(err.Error(), "scoped to a different workflow")
					return
				}

				s.NoError(err)
			})
		}
	}
}

// baseCtx holds the current org and a bearer token. Save and Read derive the state encryption
// passphrase from the bearer token.
func (s *runWorkflowScopeIntegrationSuite) baseCtx() context.Context {
	ctx := entities.WithCurrentOrg(context.Background(), &entities.Org{ID: s.org.ID, Name: s.org.Name})

	return transport.NewServerContext(ctx, &applyMockTransport{
		header: applyMockHeader{authorizationKey: "Bearer workflow-scope-token"},
	})
}

// ctxForAPIToken mirrors the API-token middleware: the workflow scope lives on the API token,
// and the robot account carrier has no WorkflowID.
func (s *runWorkflowScopeIntegrationSuite) ctxForAPIToken(token *biz.APIToken) context.Context {
	ctx := entities.WithCurrentAPIToken(s.baseCtx(), &entities.APIToken{
		ID:           token.ID.String(),
		Name:         token.Name,
		ProjectID:    token.ProjectID,
		ProjectName:  token.ProjectName,
		WorkflowID:   token.WorkflowID,
		WorkflowName: token.WorkflowName,
		Scope:        token.Scope,
		ScopeID:      token.ScopeID,
		ProjectIDs:   token.ProjectIDs,
	})
	ctx = usercontext.WithAuthzSubject(ctx, (&authz.SubjectAPIToken{ID: token.ID.String()}).String())

	return usercontext.WithRobotAccount(ctx, &usercontext.RobotAccount{
		OrgID:       s.org.ID,
		ProviderKey: attjwtmiddleware.APITokenProviderKey,
	})
}

// ctxForRobotAccount mirrors a legacy robot-account token, which is pinned to one workflow.
func (s *runWorkflowScopeIntegrationSuite) ctxForRobotAccount(wf *biz.Workflow) context.Context {
	return usercontext.WithRobotAccount(s.baseCtx(), &usercontext.RobotAccount{
		ID:          uuid.NewString(),
		WorkflowID:  wf.ID.String(),
		OrgID:       s.org.ID,
		ProviderKey: attjwtmiddleware.RobotAccountProviderKey,
	})
}

func TestRunWorkflowScopeIntegration(t *testing.T) {
	suite.Run(t, new(runWorkflowScopeIntegrationSuite))
}
