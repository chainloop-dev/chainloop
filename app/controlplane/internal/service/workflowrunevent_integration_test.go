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
	"strings"
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext/attjwtmiddleware"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/oci"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

// RecordEvent copies the checks of Store, and GetProgress copies the checks of View. No new
// policy is involved, so every caller keeps the access it has to the run itself.
type workflowRunEventRBACIntegrationSuite struct {
	testhelpers.UseCasesEachTestSuite
	org, otherOrg        *biz.Organization
	projectA, projectB   *biz.Project
	workflowA, workflowC *biz.Workflow // both in project A
	runA, runOtherOrg    *biz.WorkflowRun
	orgToken             *biz.APIToken
	workflowCToken       *biz.APIToken
	projectBToken        *biz.APIToken
	attSvc               *AttestationService
	runSvc               *WorkflowRunService
}

func TestWorkflowRunEventRBACIntegration(t *testing.T) {
	suite.Run(t, new(workflowRunEventRBACIntegrationSuite))
}

func (s *workflowRunEventRBACIntegrationSuite) SetupTest() {
	credsWriter := creds.NewReaderWriter(s.T())
	credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, mock.Anything).Return("stored-secret", nil)
	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(credsWriter))

	ctx := context.Background()
	var err error

	s.org, err = s.Organization.Create(ctx, "run-events-org")
	s.Require().NoError(err)
	s.otherOrg, err = s.Organization.Create(ctx, "run-events-other-org")
	s.Require().NoError(err)

	s.workflowA, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: workflowAName, OrgID: s.org.ID, Project: projectAName})
	s.Require().NoError(err)
	s.workflowC, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "workflow-c", OrgID: s.org.ID, Project: projectAName})
	s.Require().NoError(err)
	_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: workflowBName, OrgID: s.org.ID, Project: projectBName})
	s.Require().NoError(err)
	otherWorkflow, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: workflowAName, OrgID: s.otherOrg.ID, Project: projectAName})
	s.Require().NoError(err)

	s.projectA, err = s.Project.FindProjectByReference(ctx, s.org.ID, &biz.IdentityReference{Name: ptr(projectAName)})
	s.Require().NoError(err)
	s.projectB, err = s.Project.FindProjectByReference(ctx, s.org.ID, &biz.IdentityReference{Name: ptr(projectBName)})
	s.Require().NoError(err)

	s.runA = s.newRun(s.org.ID, s.workflowA)
	s.runOtherOrg = s.newRun(s.otherOrg.ID, otherWorkflow)

	s.orgToken, err = s.APIToken.Create(ctx, "token-org", nil, nil, &s.org.ID)
	s.Require().NoError(err)
	s.workflowCToken, err = s.APIToken.Create(ctx, "token-workflow-c", nil, nil, &s.org.ID, biz.APITokenWithProject(s.projectA), biz.APITokenWithWorkflow(s.workflowC))
	s.Require().NoError(err)
	s.projectBToken, err = s.APIToken.Create(ctx, "token-project-b", nil, nil, &s.org.ID, biz.APITokenWithProject(s.projectB))
	s.Require().NoError(err)

	authzUC := biz.NewAuthzUseCase(&biz.AuthzUseCaseConfig{
		CasbinEnforcer: s.Enforcer,
		APITokenRepo:   s.Repos.APITokenRepo,
		Logger:         s.L,
	})

	s.attSvc = NewAttestationService(&NewAttestationServiceOpts{
		WorkflowRunUC:      s.WorkflowRun,
		WorkflowUC:         s.Workflow,
		WorkflowContractUC: s.WorkflowContract,
		OrgUC:              s.Organization,
		ProjectUC:          s.Project,
		ProjectVersionUC:   s.ProjectVersion,
		RunEventUC:         s.WorkflowRunEvent,
		Opts:               []NewOpt{WithProjectUseCase(s.Project), WithEnforcer(authzUC)},
	})

	s.runSvc = NewWorkflowRunService(&NewWorkflowRunServiceOpts{
		WorkflowRunUC:      s.WorkflowRun,
		WorkflowUC:         s.Workflow,
		WorkflowContractUC: s.WorkflowContract,
		ProjectUC:          s.Project,
		ProjectVersionUC:   s.ProjectVersion,
		RunEventUC:         s.WorkflowRunEvent,
		Opts:               []NewOpt{WithProjectUseCase(s.Project), WithEnforcer(authzUC)},
	})
}

const (
	projectAName  = "project-a"
	projectBName  = "project-b"
	workflowBName = "workflow-b"
	workflowAName = "workflow-a"
	sbomMaterial  = "sbom"
)

func ptr[T any](v T) *T { return &v }

func (s *workflowRunEventRBACIntegrationSuite) newRun(orgID string, wf *biz.Workflow) *biz.WorkflowRun {
	ctx := context.Background()
	contractVersion, err := s.WorkflowContract.Describe(ctx, orgID, wf.ContractID.String(), 0)
	s.Require().NoError(err)
	//nolint:staticcheck // the run tests create their CAS backend with this helper
	backend, err := s.CASBackend.CreateOrUpdate(ctx, orgID, "repo", "username", "pass", oci.ProviderID, true)
	s.Require().NoError(err)

	run, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
		WorkflowID: wf.ID.String(), ContractRevision: contractVersion, CASBackendID: backend.ID,
	})
	s.Require().NoError(err)

	return run
}

func materialEventRequest(runID string) *pb.AttestationServiceRecordEventRequest {
	return &pb.AttestationServiceRecordEventRequest{
		WorkflowRunId: runID,
		Event: &pb.WorkflowRunEvent{
			Type:   pb.WorkflowRunEvent_TYPE_MATERIAL,
			Key:    "chainloop.material.sbom",
			Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
			Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{
				Name: sbomMaterial, MaterialType: "SBOM_CYCLONEDX_JSON", Value: "sbom.json",
			}},
		},
	}
}

type runEventOutcome int

const (
	allowed runEventOutcome = iota
	forbidden
	notFound
)

func (s *workflowRunEventRBACIntegrationSuite) assertOutcome(want runEventOutcome, err error) {
	s.T().Helper()
	switch want {
	case allowed:
		s.Require().NoError(err)
	case forbidden:
		s.Require().Error(err)
		s.True(kerrors.IsForbidden(err), "expected forbidden, got %v", err)
	case notFound:
		s.Require().Error(err)
		s.True(kerrors.IsNotFound(err), "expected not found, got %v", err)
	}
}

// The caller table of plan step 04
func (s *workflowRunEventRBACIntegrationSuite) TestCallerTable() {
	testCases := []struct {
		name string
		// attestation context, as the attestation middlewares build it
		attCtx func() context.Context
		// regular API context, as the authn middlewares build it
		apiCtx     func() context.Context
		runID      func() string
		wantRecord runEventOutcome
		wantView   runEventOutcome
	}{
		{
			name:       "org API token, accepted by Store",
			attCtx:     func() context.Context { return s.attCtxForToken(s.org, s.orgToken) },
			apiCtx:     func() context.Context { return s.apiCtxForToken(s.org, s.orgToken) },
			runID:      func() string { return s.runA.ID.String() },
			wantRecord: allowed,
			wantView:   allowed,
		},
		{
			name:       "project admin user, accepted by Store",
			attCtx:     func() context.Context { return s.attCtxForUser(s.org, authz.RoleProjectAdmin) },
			apiCtx:     func() context.Context { return s.apiCtxForUser(s.org, authz.RoleProjectAdmin) },
			runID:      func() string { return s.runA.ID.String() },
			wantRecord: allowed,
			wantView:   allowed,
		},
		{
			name:       "token pinned to another workflow of the same project",
			attCtx:     func() context.Context { return s.attCtxForToken(s.org, s.workflowCToken) },
			apiCtx:     func() context.Context { return s.apiCtxForToken(s.org, s.workflowCToken) },
			runID:      func() string { return s.runA.ID.String() },
			wantRecord: forbidden,
			// as for View, which allows the project of the token
			wantView: allowed,
		},
		{
			name:       "API token scoped to another project",
			attCtx:     func() context.Context { return s.attCtxForToken(s.org, s.projectBToken) },
			apiCtx:     func() context.Context { return s.apiCtxForToken(s.org, s.projectBToken) },
			runID:      func() string { return s.runA.ID.String() },
			wantRecord: forbidden,
			wantView:   forbidden,
		},
		{
			name:       "user who can only view the project",
			attCtx:     func() context.Context { return s.attCtxForUser(s.org, authz.RoleProjectViewer) },
			apiCtx:     func() context.Context { return s.apiCtxForUser(s.org, authz.RoleProjectViewer) },
			runID:      func() string { return s.runA.ID.String() },
			wantRecord: forbidden,
			wantView:   allowed,
		},
		{
			name:       "user with no access to the project",
			attCtx:     func() context.Context { return s.attCtxForUser(s.org, "") },
			apiCtx:     func() context.Context { return s.apiCtxForUser(s.org, "") },
			runID:      func() string { return s.runA.ID.String() },
			wantRecord: forbidden,
			wantView:   forbidden,
		},
		{
			name:       "org API token, run in another organization",
			attCtx:     func() context.Context { return s.attCtxForToken(s.org, s.orgToken) },
			apiCtx:     func() context.Context { return s.apiCtxForToken(s.org, s.orgToken) },
			runID:      func() string { return s.runOtherOrg.ID.String() },
			wantRecord: notFound,
			wantView:   notFound,
		},
		{
			name:       "project admin user, run in another organization",
			attCtx:     func() context.Context { return s.attCtxForUser(s.org, authz.RoleProjectAdmin) },
			apiCtx:     func() context.Context { return s.apiCtxForUser(s.org, authz.RoleProjectAdmin) },
			runID:      func() string { return s.runOtherOrg.ID.String() },
			wantRecord: notFound,
			wantView:   notFound,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			_, err := s.attSvc.RecordEvent(tc.attCtx(), materialEventRequest(tc.runID()))
			s.assertOutcome(tc.wantRecord, err)

			// Store applies the same checks before it looks at the bundle
			_, storeErr := s.attSvc.Store(tc.attCtx(), &pb.AttestationServiceStoreRequest{WorkflowRunId: tc.runID(), AttestationBundle: []byte("{}")})
			if tc.wantRecord == allowed {
				s.Error(storeErr, "an invalid bundle never stores")
				s.False(kerrors.IsForbidden(storeErr) || kerrors.IsNotFound(storeErr), "Store must accept this caller, got %v", storeErr)
			} else {
				s.assertOutcome(tc.wantRecord, storeErr)
			}

			_, err = s.runSvc.GetProgress(tc.apiCtx(), &pb.WorkflowRunServiceGetProgressRequest{WorkflowRunId: tc.runID()})
			s.assertOutcome(tc.wantView, err)

			_, viewErr := s.runSvc.View(tc.apiCtx(), &pb.WorkflowRunServiceViewRequest{Ref: &pb.WorkflowRunServiceViewRequest_Id{Id: tc.runID()}})
			s.assertOutcome(tc.wantView, viewErr)
		})
	}
}

func (s *workflowRunEventRBACIntegrationSuite) TestRecordAndGetProgress() {
	ctx := s.attCtxForToken(s.org, s.orgToken)
	runID := s.runA.ID.String()

	_, err := s.attSvc.RecordEvent(ctx, materialEventRequest(runID))
	s.Require().NoError(err)

	view := func() *pb.WorkflowRunServiceGetProgressResponse {
		resp, err := s.runSvc.GetProgress(s.apiCtxForToken(s.org, s.orgToken), &pb.WorkflowRunServiceGetProgressRequest{WorkflowRunId: runID})
		s.Require().NoError(err)
		return resp
	}

	res := view()
	s.Require().Len(res.GetEvents(), 1)

	got := res.GetEvents()[0]
	s.Equal(pb.WorkflowRunEvent_SOURCE_CLI, got.GetSource(), "the server sets the source")
	s.NotEmpty(got.GetId())
	s.NotNil(got.GetCreatedAt())
	s.Equal(sbomMaterial, got.GetMaterial().GetName())
	s.Equal("sbom.json", got.GetMaterial().GetValue())

	// a run in progress has its progress, built from the events
	s.Require().NotNil(res.GetProgress())
	var provided bool
	for _, m := range res.GetProgress().GetMaterials() {
		if m.GetName() == sbomMaterial {
			provided = m.GetStatus() == pb.WorkflowRunProgress_STATUS_PROVIDED
		}
	}
	s.True(provided, "the added material shows as provided")

	// a store closes the timeline, and the run accepts no more events
	s.Require().NoError(s.WorkflowRun.MarkAsFinished(context.Background(), runID, biz.WorkflowRunSuccess, ""))
	_, err = s.attSvc.RecordEvent(ctx, materialEventRequest(runID))
	s.Require().Error(err)
	s.Contains(err.Error(), "not in progress")

	// a finished run keeps its timeline, and has no progress
	res = view()
	s.Nil(res.GetProgress())
	s.Require().Len(res.GetEvents(), 2)
	closing := res.GetEvents()[1]
	s.Equal(pb.WorkflowRunEvent_SOURCE_CONTROL_PLANE, closing.GetSource())
	s.Equal(pb.WorkflowRunEvent_STATUS_SUCCEEDED, closing.GetStatus())
}

func (s *workflowRunEventRBACIntegrationSuite) TestRecordCustomEvent() {
	ctx := s.attCtxForToken(s.org, s.orgToken)
	runID := s.runA.ID.String()

	for _, st := range []pb.WorkflowRunEvent_Status{pb.WorkflowRunEvent_STATUS_STARTED, pb.WorkflowRunEvent_STATUS_SUCCEEDED} {
		_, err := s.attSvc.RecordEvent(ctx, &pb.AttestationServiceRecordEventRequest{WorkflowRunId: runID, Event: &pb.WorkflowRunEvent{
			Type: pb.WorkflowRunEvent_TYPE_CUSTOM, Key: "sast-scan", Status: st, Message: "Semgrep, ruleset p/ci",
		}})
		s.Require().NoError(err)
	}

	resp, err := s.runSvc.GetProgress(s.apiCtxForToken(s.org, s.orgToken), &pb.WorkflowRunServiceGetProgressRequest{WorkflowRunId: runID})
	s.Require().NoError(err)
	s.Require().Len(resp.GetEvents(), 2)
	for _, e := range resp.GetEvents() {
		s.Equal(pb.WorkflowRunEvent_TYPE_CUSTOM, e.GetType())
		s.Equal(pb.WorkflowRunEvent_SOURCE_CLI, e.GetSource())
		s.Equal("sast-scan", e.GetKey())
		s.Equal("Semgrep, ruleset p/ci", e.GetMessage())
		s.Nil(e.GetAttributes())
	}
	s.Equal(pb.WorkflowRunEvent_STATUS_SUCCEEDED, resp.GetEvents()[1].GetStatus())
	// a custom step does not count as a material
	s.Zero(resp.GetProgress().GetRequiredProvided())
}

func (s *workflowRunEventRBACIntegrationSuite) TestRecordSkippedCustomEvent() {
	ctx := s.attCtxForToken(s.org, s.orgToken)
	runID := s.runA.ID.String()

	_, err := s.attSvc.RecordEvent(ctx, &pb.AttestationServiceRecordEventRequest{WorkflowRunId: runID, Event: &pb.WorkflowRunEvent{
		Type: pb.WorkflowRunEvent_TYPE_CUSTOM, Key: "dast-scan", Status: pb.WorkflowRunEvent_STATUS_SKIPPED, Message: "no web target",
	}})
	s.Require().NoError(err)

	resp, err := s.runSvc.GetProgress(s.apiCtxForToken(s.org, s.orgToken), &pb.WorkflowRunServiceGetProgressRequest{WorkflowRunId: runID})
	s.Require().NoError(err)
	s.Require().Len(resp.GetEvents(), 1)
	s.Equal(pb.WorkflowRunEvent_STATUS_SKIPPED, resp.GetEvents()[0].GetStatus())
	s.Equal("no web target", resp.GetEvents()[0].GetMessage())
}

func (s *workflowRunEventRBACIntegrationSuite) TestRecordEventValidation() {
	ctx := s.attCtxForToken(s.org, s.orgToken)
	runID := s.runA.ID.String()

	testCases := []struct {
		name  string
		event *pb.WorkflowRunEvent
	}{
		{
			name: "attributes that do not match the type",
			event: &pb.WorkflowRunEvent{
				Type: pb.WorkflowRunEvent_TYPE_ATTESTATION, Key: "chainloop.attestation", Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
				Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{Name: sbomMaterial}},
			},
		},
		{
			name: "key that is not automatic",
			event: &pb.WorkflowRunEvent{
				Type: pb.WorkflowRunEvent_TYPE_MATERIAL, Key: "sbom", Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
			},
		},
		{
			name: "custom key with a dot",
			event: &pb.WorkflowRunEvent{
				Type: pb.WorkflowRunEvent_TYPE_CUSTOM, Key: "chainloop.attestation", Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
			},
		},
		{
			name: "custom key over 64 characters",
			event: &pb.WorkflowRunEvent{
				Type: pb.WorkflowRunEvent_TYPE_CUSTOM, Key: strings.Repeat("a", 65), Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
			},
		},
		{
			name: "skipped event that is not custom",
			event: &pb.WorkflowRunEvent{
				Type: pb.WorkflowRunEvent_TYPE_MATERIAL, Key: "chainloop.material.sbom", Status: pb.WorkflowRunEvent_STATUS_SKIPPED,
			},
		},
		{
			name: "custom event with attributes",
			event: &pb.WorkflowRunEvent{
				Type: pb.WorkflowRunEvent_TYPE_CUSTOM, Key: "sast-scan", Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
				Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{Name: sbomMaterial}},
			},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			_, err := s.attSvc.RecordEvent(ctx, &pb.AttestationServiceRecordEventRequest{WorkflowRunId: runID, Event: tc.event})
			s.Require().Error(err)
			s.True(kerrors.IsBadRequest(err), "expected bad request, got %v", err)
		})
	}
}

// attCtxForToken mirrors the context the API-token attestation middleware produces
func (s *workflowRunEventRBACIntegrationSuite) attCtxForToken(org *biz.Organization, token *biz.APIToken) context.Context {
	ctx := s.apiCtxForToken(org, token)
	return usercontext.WithRobotAccount(ctx, &usercontext.RobotAccount{OrgID: org.ID, ProviderKey: attjwtmiddleware.APITokenProviderKey})
}

// apiCtxForToken mirrors the context of a regular API call authenticated with an API token
func (s *workflowRunEventRBACIntegrationSuite) apiCtxForToken(org *biz.Organization, token *biz.APIToken) context.Context {
	ctx := entities.WithCurrentOrg(context.Background(), &entities.Org{ID: org.ID, Name: org.Name})
	ctx = entities.WithCurrentAPIToken(ctx, &entities.APIToken{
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
	return usercontext.WithAuthzSubject(ctx, (&authz.SubjectAPIToken{ID: token.ID.String()}).String())
}

// attCtxForUser mirrors the context WithAttestationContextFromUser produces for an org member
func (s *workflowRunEventRBACIntegrationSuite) attCtxForUser(org *biz.Organization, projectRole authz.Role) context.Context {
	ctx := s.apiCtxForUser(org, projectRole)
	return usercontext.WithRobotAccount(ctx, &usercontext.RobotAccount{OrgID: org.ID, ProviderKey: attjwtmiddleware.UserTokenProviderKey})
}

// apiCtxForUser builds an org member with the given role on project A, or no project role when empty
func (s *workflowRunEventRBACIntegrationSuite) apiCtxForUser(org *biz.Organization, projectRole authz.Role) context.Context {
	ctx := entities.WithCurrentOrg(context.Background(), &entities.Org{ID: org.ID, Name: org.Name})
	ctx = entities.WithCurrentUser(ctx, &entities.User{ID: uuid.NewString()})
	ctx = usercontext.WithAuthzSubject(ctx, string(authz.RoleOrgMember))

	membership := &entities.Membership{UserID: uuid.New()}
	if projectRole != "" {
		membership.Resources = []*entities.ResourceMembership{
			{Role: projectRole, ResourceType: authz.ResourceTypeProject, ResourceID: s.projectA.ID},
		}
	}

	return entities.WithMembership(ctx, membership)
}
