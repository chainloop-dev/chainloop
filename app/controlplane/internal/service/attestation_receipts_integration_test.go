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
	"errors"
	"fmt"
	"sync"
	"testing"

	cpAPI "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext/attjwtmiddleware"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	bizMocks "github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/mocks"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/oci"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The digest of both materials of the attestation
const receiptMaterialDigest = "sha256:16159bb881eb4ab7eb5d8afc5350b0feeed1e31c0a268e355e74f9ccbe885e0c"

// A push gives a project access to an artifact only when the project has its upload receipt.
type uploadReceiptIntegrationSuite struct {
	testhelpers.UseCasesEachTestSuite
	org       *biz.Organization
	workflow  *biz.Workflow
	contract  *biz.WorkflowContractWithVersion
	backend   *biz.CASBackend
	casClient *bizMocks.CASClient
	svc       *AttestationService
	bundle    []byte
}

func (s *uploadReceiptIntegrationSuite) SetupTest() {
	credsWriter := creds.NewReaderWriter(s.T())
	credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, mock.Anything).Return("stored-OCI-secret", nil)
	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(credsWriter))

	ctx := context.Background()
	var err error
	s.org, err = s.Organization.Create(ctx, "receipt-org")
	s.Require().NoError(err)
	s.backend, err = s.CASBackend.Create(ctx, s.org.ID, "receipt-backend", "my-location", "", oci.ProviderID, nil, true, false, nil)
	s.Require().NoError(err)
	s.workflow, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: workflowAName, OrgID: s.org.ID, Project: projectAName})
	s.Require().NoError(err)
	s.contract, err = s.WorkflowContract.Describe(ctx, s.org.ID, s.workflow.ContractID.String(), 0)
	s.Require().NoError(err)

	credsUC, err := biz.NewCASCredentialsUseCase(&conf.Auth{CasRobotAccountPrivateKeyPath: "../../pkg/biz/testdata/test-key.ec.pem"})
	s.Require().NoError(err)

	s.casClient = bizMocks.NewCASClient(s.T())
	s.svc = NewAttestationService(&NewAttestationServiceOpts{
		WorkflowRunUC:     s.WorkflowRun,
		WorkflowUC:        s.Workflow,
		CASMappingUseCase: s.CASMapping,
		OCIUC:             s.CASBackend,
		CasCredsUseCase:   credsUC,
		ReferrerUC:        s.Referrer,
		ProjectVersionUC:  s.ProjectVersion,
		PromUC:            s.Prometheus,
		AttestationUC:     biz.NewAttestationUseCase(s.casClient, s.L),
		Opts:              []NewOpt{WithProjectUseCase(s.Project)},
	})
	s.bundle = testhelpers.BundleBytesFromEnvelope(s.T(), "../../pkg/biz/testdata/attestations/full.json")
}

func (s *uploadReceiptIntegrationSuite) newRun(backendID uuid.UUID) *biz.WorkflowRun {
	ctx := context.Background()
	run, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
		WorkflowID: s.workflow.ID.String(), ContractRevision: s.contract, CASBackendID: backendID,
		RunnerType: "runnerType", RunnerRunURL: "runURL",
	})
	s.Require().NoError(err)
	run, err = s.WorkflowRun.GetByIDInOrg(ctx, s.org.ID, run.ID.String())
	s.Require().NoError(err)

	return run
}

func (s *uploadReceiptIntegrationSuite) store(run *biz.WorkflowRun) error {
	_, err := s.svc.storeAttestation(context.Background(), s.bundle, &usercontext.RobotAccount{OrgID: s.org.ID}, s.workflow, run, nil)
	return err
}

func (s *uploadReceiptIntegrationSuite) onReceipt(found bool, err error) *mock.Call {
	return s.casClient.On("HasUploadReceipt", mock.Anything, string(s.backend.Provider), s.backend.SecretName, s.backend.OrganizationID, s.workflow.ProjectID, receiptMaterialDigest).Return(found, err)
}

// readable tells if the project got download access to the material
func (s *uploadReceiptIntegrationSuite) readable() bool {
	orgID := uuid.MustParse(s.org.ID)
	_, err := s.CASMapping.FindCASMappingForDownloadByOrg(context.Background(), receiptMaterialDigest, []uuid.UUID{orgID}, biz.RBACScopes{orgID: {ProjectIDs: []uuid.UUID{s.workflow.ProjectID}}})
	if err != nil {
		s.Require().True(biz.IsNotFound(err), err)
	}

	return err == nil
}

func (s *uploadReceiptIntegrationSuite) TestReceipt() {
	uploaded := make(chan struct{})
	// Two materials have the same digest, which is checked once
	s.onReceipt(true, nil).Once()
	s.casClient.On("Upload", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { close(uploaded) }).Return(nil).Once()

	s.Require().NoError(s.store(s.newRun(s.backend.ID)))
	<-uploaded
	s.True(s.readable())
}

func (s *uploadReceiptIntegrationSuite) TestNoReceipt() {
	run := s.newRun(s.backend.ID)
	s.onReceipt(false, nil).Once()

	// The mock fails the test if the attestation is uploaded
	err := s.store(run)
	s.Require().Error(err)
	s.Equal(codes.InvalidArgument, status.Code(err))
	s.ErrorContains(err, "the project did not upload the file")
	s.ErrorContains(err, receiptMaterialDigest)
	s.False(s.readable())

	got, err := s.WorkflowRun.GetByIDInOrg(context.Background(), s.org.ID, run.ID.String())
	s.Require().NoError(err)
	s.Empty(got.Attestation.Digest)
	s.Equal(string(biz.WorkflowRunInitialized), got.State)
}

func (s *uploadReceiptIntegrationSuite) TestStorageError() {
	run := s.newRun(s.backend.ID)
	s.onReceipt(false, status.Error(codes.FailedPrecondition, "the CAS backend can't access its storage")).Once()

	s.Equal(codes.FailedPrecondition, status.Code(s.store(run)))
	s.False(s.readable())
}

func (s *uploadReceiptIntegrationSuite) TestTransientErrorIsRetried() {
	s.onReceipt(false, errors.New("timeout")).Times(4)
	s.onReceipt(true, nil).Once()

	refs := []*biz.CASMappingLookupRef{{Name: sbomMaterial, Digest: receiptMaterialDigest}}
	s.NoError(s.svc.checkUploadReceipts(context.Background(), refs, s.workflow.ProjectID, s.backend))
}

// A storage that refuses part of a large push must not fail it.
func (s *uploadReceiptIntegrationSuite) TestOverloadedStorageIsRetried() {
	const files = 2 * maxConcurrentReceiptChecks

	var attempts sync.Map
	s.casClient.EXPECT().HasUploadReceipt(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _, _ string, _, _ uuid.UUID, digest string) (bool, error) {
			if _, retried := attempts.LoadOrStore(digest, true); !retried {
				return false, status.Error(codes.ResourceExhausted, "slow down")
			}
			return true, nil
		}).Times(2 * files)

	refs := make([]*biz.CASMappingLookupRef, 0, files)
	for i := range files {
		refs = append(refs, &biz.CASMappingLookupRef{Name: sbomMaterial, Digest: fmt.Sprintf("sha256:%064x", i)})
	}
	s.NoError(s.svc.checkUploadReceipts(context.Background(), refs, s.workflow.ProjectID, s.backend))
}

// The client controls the name of a material, so a name must not skip the check.
func (s *uploadReceiptIntegrationSuite) TestMaterialNamedAttestation() {
	s.onReceipt(false, nil).Once()

	refs := []*biz.CASMappingLookupRef{{Name: "attestation", Digest: receiptMaterialDigest}}
	s.True(biz.IsErrValidation(s.svc.checkUploadReceipts(context.Background(), refs, s.workflow.ProjectID, s.backend)))
}

func (s *uploadReceiptIntegrationSuite) TestPanicFailsTheCheck() {
	s.onReceipt(false, nil).Panic("boom").Once()

	refs := []*biz.CASMappingLookupRef{{Name: sbomMaterial, Digest: receiptMaterialDigest}}
	s.Error(s.svc.checkUploadReceipts(context.Background(), refs, s.workflow.ProjectID, s.backend))
}

func (s *uploadReceiptIntegrationSuite) TestInlineBackendNeedsNoReceipt() {
	inline, err := s.CASBackend.CreateInlineBackend(context.Background(), s.org.ID)
	s.Require().NoError(err)

	s.NoError(s.store(s.newRun(inline.ID)))
}

func (s *uploadReceiptIntegrationSuite) TestUploadTokenClaims() {
	run := s.newRun(s.backend.ID)
	token, err := s.APIToken.Create(context.Background(), "upload-token", nil, nil, &s.org.ID)
	s.Require().NoError(err)

	testCases := []struct {
		name         string
		system       bool
		askInternal  bool
		wantInternal bool
	}{
		{name: "customer token"},
		{name: "customer token that asks for the internal mark", askInternal: true},
		// The sandbox jobs of the platform: their uploads count in the usage
		{name: "system token", system: true},
		{name: "system token that asks for the internal mark", system: true, askInternal: true, wantInternal: true},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			ctx := entities.WithCurrentOrg(context.Background(), &entities.Org{ID: s.org.ID, Name: s.org.Name})
			ctx = entities.WithCurrentAPIToken(ctx, &entities.APIToken{ID: token.ID.String(), Name: token.Name, Scope: token.Scope, ScopeID: token.ScopeID, IsSystem: tc.system})
			ctx = usercontext.WithAuthzSubject(ctx, (&authz.SubjectAPIToken{ID: token.ID.String()}).String())
			ctx = usercontext.WithRobotAccount(ctx, &usercontext.RobotAccount{OrgID: s.org.ID, ProviderKey: attjwtmiddleware.APITokenProviderKey})

			resp, err := s.svc.GetUploadCreds(ctx, &cpAPI.AttestationServiceGetUploadCredsRequest{WorkflowRunId: run.ID.String(), SourceInternal: tc.askInternal})
			s.Require().NoError(err)

			claims := &casJWT.Claims{}
			_, _, err = jwt.NewParser().ParseUnverified(resp.GetResult().GetToken(), claims)
			s.Require().NoError(err)
			s.Equal(s.workflow.ProjectID.String(), claims.ProjectID)
			s.Equal(casJWT.Uploader, claims.Role)
			s.Equal(tc.wantInternal, claims.SourceInternal)
		})
	}
}

func TestUploadReceiptIntegration(t *testing.T) {
	suite.Run(t, new(uploadReceiptIntegrationSuite))
}
