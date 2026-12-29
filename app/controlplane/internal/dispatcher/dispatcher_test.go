//
// Copyright 2023-2026 The Chainloop Authors.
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

package dispatcher

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	v1 "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/mocks"
	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	mockedSDK "github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1/mocks"
	attestationv1 "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/oci"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

var integrationInfoBuilder = func(b sdk.FanOut) *dispatchItem {
	return &dispatchItem{
		plugin:             b,
		registrationConfig: []byte("deadbeef"),
		attachmentConfig:   []byte("deadbeef"),
		credentials:        nil,
	}
}

func (s *dispatcherTestSuite) TestLoadInputsEnvelope() {
	queue := dispatchQueue{integrationInfoBuilder(s.ociIntegrationBackend)}
	envelope, err := testEnvelope("testdata/attestation.json")
	require.NoError(s.T(), err)

	s.ociIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "CONTAINER_IMAGE").Return(true)
	s.ociIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "SBOM_CYCLONEDX_JSON").Return(false)
	s.ociIntegrationBackend.(*mockedSDK.FanOut).On("String").Return("mocked-integration")

	err = s.dispatcher.loadInputs(context.TODO(), queue, envelope, s.workflow, nil)
	assert.NoError(s.T(), err)

	// Only one integration is registered
	require.Len(s.T(), queue, 1)

	// Check that the integration is the OCI one
	dispatchItem := queue[0]
	assert.Equal(s.T(), s.ociIntegrationBackend, dispatchItem.plugin)

	got := dispatchItem.attestation
	require.NotNil(s.T(), got)

	// It contains the envelope and its hash
	assert.Equal(s.T(), envelope, got.Envelope)
	assert.Equal(s.T(), "33683275ee73f7f019d57b7522dfdfa1eb737b6a7c61e9c4dc2a03a48ef6e1ef", got.Hash.Hex)

	// And the statement and predicate
	assert.NotNil(s.T(), got.Statement)
	assert.NotNil(s.T(), got.Predicate)
	// And it contains the actual information from the envelope
	assert.Len(s.T(), got.Predicate.GetMaterials(), 3)
}

func (s *dispatcherTestSuite) TestLoadInputsMaterials() {
	queue := dispatchQueue{
		integrationInfoBuilder(s.ociIntegrationBackend),
		integrationInfoBuilder(s.containerIntegrationBackend),
		integrationInfoBuilder(s.cdxIntegrationBackend),
	}

	s.ociIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "CONTAINER_IMAGE").Return(false)
	s.ociIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "SBOM_CYCLONEDX_JSON").Return(false)
	s.containerIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "CONTAINER_IMAGE").Return(true)
	s.containerIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "SBOM_CYCLONEDX_JSON").Return(false)
	s.containerIntegrationBackend.(*mockedSDK.FanOut).On("String").Return("mocked-integration")
	s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "CONTAINER_IMAGE").Return(false)
	s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "SBOM_CYCLONEDX_JSON").Return(true)
	s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("String").Return("mocked-integration")

	envelope, err := testEnvelope("testdata/attestation.json")
	require.NoError(s.T(), err)

	backend := s.createCASBackend("backend", false)
	s.createCASMapping(sbomDigest, backend, &s.workflow.ProjectID)

	// Simulate SBOM download
	s.casClient.On("Download", mock.Anything, string(backend.Provider), backend.SecretName, uuid.MustParse(s.org.ID), mock.Anything, sbomDigest).
		Return(nil).Run(func(args mock.Arguments) {
		buf := bytes.NewBuffer([]byte("SBOM Content"))
		_, err := io.Copy(args.Get(4).(io.Writer), buf)
		s.NoError(err)
	})

	err = s.dispatcher.loadInputs(context.TODO(), queue, envelope, s.workflow, backend)
	assert.NoError(s.T(), err)
	require.Len(s.T(), queue, 3)

	// OCI integration has no materials
	assert.Equal(s.T(), "OCI_INTEGRATION", queue[0].plugin.Describe().ID)
	assert.Len(s.T(), queue[0].materials, 0)

	// Container integration has container image information
	dispathItem, materials := queue[1], queue[1].materials
	assert.Equal(s.T(), "CONTAINER_INTEGRATION", dispathItem.plugin.Describe().ID)
	assert.Len(s.T(), materials, 1)
	assert.Equal(s.T(), "image", materials[0].Name)
	assert.Equal(s.T(), "sha256:264f55a6ff9cec2f4742a9faacc033b29f65c04dd4480e71e23579d484288d61", materials[0].Hash.String())
	assert.Equal(s.T(), "index.docker.io/bitnami/nginx", string(materials[0].Content))

	// Dependency-Track integration has two sboms with the content already downloaded
	dispathItem, materials = queue[2], queue[2].materials
	assert.Equal(s.T(), "SBOM_INTEGRATION", dispathItem.plugin.Describe().ID)

	require.Len(s.T(), materials, 2)
	assert.Equal(s.T(), "skynet-sbom", materials[0].Name)
	assert.Equal(s.T(), "SBOM Content", string(materials[0].Content))

	assert.Equal(s.T(), "skynet2-sbom", materials[1].Name)
	assert.Equal(s.T(), "SBOM Content", string(materials[1].Content))
}

// Only the materials stored in the CAS for the project of the workflow are downloaded and sent to the integrations.
func (s *dispatcherTestSuite) TestLoadInputsMaterialsProjectScope() {
	const (
		ownDigest     = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		foreignDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
		orgDigest     = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
		unknownDigest = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
	)

	otherWorkflow, err := s.Workflow.Create(context.Background(), &biz.WorkflowCreateOpts{Name: "other-workflow", OrgID: s.org.ID, Project: "other-project"})
	s.Require().NoError(err)
	s.Require().NotEqual(s.workflow.ProjectID, otherWorkflow.ProjectID)

	ownBackend, foreignBackend := s.createCASBackend("own-backend", false), s.createCASBackend("foreign-backend", false)
	inlineBackend := &biz.CASBackend{Provider: biz.CASBackendInline, Inline: true}
	// An earlier run stored the same artifact in the default backend. The download uses the backend of the current run.
	s.createCASMapping(ownDigest, s.createCASBackend("default-backend", true), &s.workflow.ProjectID)
	s.createCASMapping(ownDigest, ownBackend, &s.workflow.ProjectID)
	// Another project stores the same artifact in another backend
	s.createCASMapping(ownDigest, foreignBackend, &otherWorkflow.ProjectID)
	s.createCASMapping(foreignDigest, foreignBackend, &otherWorkflow.ProjectID)
	s.createCASMapping(orgDigest, ownBackend, nil)

	s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", "SBOM_CYCLONEDX_JSON").Return(true)
	s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("String").Return("mocked-integration")

	own, foreign := s.newTestMaterial("own", ownDigest, ""), s.newTestMaterial("foreign", foreignDigest, "")
	inline := s.newTestMaterial("inline", unknownDigest, "inline content")

	wantInline := map[string]string{"inline": "inline content"}

	testCases := []struct {
		name      string
		materials []*structpb.Value
		// backend of the workflow run, ownBackend if empty
		backend *biz.CASBackend
		// content of the dispatched materials by name
		want map[string]string
		// the material of the project is downloaded, once
		wantDownload bool
	}{
		{
			name:         "stored for the project",
			materials:    []*structpb.Value{own},
			want:         map[string]string{"own": "own content"},
			wantDownload: true,
		},
		{
			name:      "stored for another project",
			materials: []*structpb.Value{foreign},
		},
		{
			name:      "stored without a project",
			materials: []*structpb.Value{s.newTestMaterial("org", orgDigest, "")},
		},
		{
			name:      "not stored",
			materials: []*structpb.Value{s.newTestMaterial("unknown", unknownDigest, "")},
		},
		{
			name:      "embedded in the attestation",
			materials: []*structpb.Value{inline},
			want:      wantInline,
		},
		{
			name:      "the run has an inline backend",
			materials: []*structpb.Value{own, inline},
			backend:   inlineBackend,
			want:      wantInline,
		},
		{
			name:         "a skipped material does not stop the others",
			materials:    []*structpb.Value{foreign, own, inline},
			want:         map[string]string{"own": "own content", "inline": "inline content"},
			wantDownload: true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// The mock fails on any other download
			casClient := mocks.NewCASClient(s.T())
			if tc.wantDownload {
				casClient.On("Download", mock.Anything, string(ownBackend.Provider), ownBackend.SecretName, uuid.MustParse(s.org.ID), mock.Anything, ownDigest).
					Return(nil).Once().Run(func(args mock.Arguments) {
					_, err := io.WriteString(args.Get(4).(io.Writer), "own content")
					s.NoError(err)
				})
			}
			s.dispatcher.casClient = casClient

			backend := ownBackend
			if tc.backend != nil {
				backend = tc.backend
			}

			envelope := s.envelopeWithMaterials(tc.materials...)
			// Two integrations are subscribed to the same material type
			queue := dispatchQueue{integrationInfoBuilder(s.cdxIntegrationBackend), integrationInfoBuilder(s.cdxIntegrationBackend)}
			s.Require().NoError(s.dispatcher.loadInputs(context.Background(), queue, envelope, s.workflow, backend))

			for _, item := range queue {
				s.Require().NotNil(item.attestation)
				s.Equal(envelope, item.attestation.Envelope)

				s.Len(item.materials, len(tc.want))
				for _, m := range item.materials {
					s.Equal(tc.want[m.Name], string(m.Content))
				}
			}
		})
	}

	s.Run("lookup errors are returned", func() {
		s.dispatcher.casClient = mocks.NewCASClient(s.T())

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		queue := dispatchQueue{integrationInfoBuilder(s.cdxIntegrationBackend)}
		err := s.dispatcher.loadInputs(ctx, queue, s.envelopeWithMaterials(own), s.workflow, ownBackend)
		s.ErrorIs(err, context.Canceled)
		s.Empty(queue[0].materials)
	})
}

// Run downloads the materials from the CAS backend of the workflow run and sends them to the integrations.
func (s *dispatcherTestSuite) TestRun() {
	const (
		digest  = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		content = "SBOM of the run"
	)
	ctx := context.Background()

	backend := s.createCASBackend("run-backend", false)
	s.createCASMapping(digest, s.createCASBackend("default-backend", true), &s.workflow.ProjectID)
	s.createCASMapping(digest, backend, &s.workflow.ProjectID)

	contract, err := s.WorkflowContract.Describe(ctx, s.org.ID, s.workflow.ContractID.String(), 0)
	s.Require().NoError(err)
	run, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
		WorkflowID: s.workflow.ID.String(), ContractRevision: contract, CASBackendID: backend.ID,
	})
	s.Require().NoError(err)

	s.casClient.On("Download", mock.Anything, string(backend.Provider), backend.SecretName, uuid.MustParse(s.org.ID), mock.Anything, digest).
		Return(nil).Once().Run(func(args mock.Arguments) {
		_, err := io.WriteString(args.Get(4).(io.Writer), content)
		s.NoError(err)
	})

	// The SBOM integration is attached twice, the others do not receive materials
	const attached = 4
	requests := make(chan *sdk.ExecutionRequest, attached)
	for _, b := range []sdk.FanOut{s.cdxIntegrationBackend, s.containerIntegrationBackend, s.ociIntegrationBackend} {
		m := b.(*mockedSDK.FanOut)
		m.On("String").Return("mocked-integration")
		m.On("IsSubscribedTo", "SBOM_CYCLONEDX_JSON").Return(b == s.cdxIntegrationBackend)
		m.On("Execute", mock.Anything, mock.Anything).Return(nil).Run(func(args mock.Arguments) {
			requests <- args.Get(1).(*sdk.ExecutionRequest)
		})
	}

	s.dispatcher.wfUC, s.dispatcher.wfRunUC = s.Workflow, s.WorkflowRun
	s.Require().NoError(s.dispatcher.Run(ctx, &RunOpts{
		Envelope: s.envelopeWithMaterials(s.newTestMaterial("sbom", digest, "")),
		OrgID:    s.org.ID, WorkflowID: s.workflow.ID.String(), WorkflowRunID: run.ID.String(),
	}))

	var contents []string
	for range attached {
		select {
		case req := <-requests:
			s.Equal(run.ID.String(), req.WorkflowRun.ID)
			for _, m := range req.Input.Materials {
				contents = append(contents, string(m.Content))
			}
		case <-time.After(10 * time.Second):
			s.FailNow("integration not executed")
		}
	}
	s.Equal([]string{content, content}, contents)
}

// digest of the SBOMs in testdata/attestation.json
const sbomDigest = "sha256:16159bb881eb4ab7eb5d8afc5350b0feeed1e31c0a268e355e74f9ccbe885e0c"

func (s *dispatcherTestSuite) createCASBackend(name string, isDefault bool) *biz.CASBackend {
	secretName := "secret-" + name
	s.credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, mock.Anything).Return(secretName, nil).Once()
	backend, err := s.CASBackend.Create(context.Background(), s.org.ID, name, "my-location", "", oci.ProviderID, nil, isDefault, false, nil)
	s.Require().NoError(err)
	s.Require().Equal(secretName, backend.SecretName)

	return backend
}

func (s *dispatcherTestSuite) createCASMapping(digest string, backend *biz.CASBackend, projectID *uuid.UUID) {
	_, err := s.CASMapping.Create(context.Background(), digest, backend.ID.String(), &biz.CASMappingCreateOpts{ProjectID: projectID})
	s.Require().NoError(err)
}

// newTestMaterial returns an SBOM that is uploaded to the CAS, or embedded in the attestation if it has inline content
func (s *dispatcherTestSuite) newTestMaterial(name, digest, inlineContent string) *structpb.Value {
	material, err := structpb.NewValue(map[string]any{
		"name":    name + ".json",
		"digest":  map[string]any{"sha256": strings.TrimPrefix(digest, "sha256:")},
		"content": []byte(inlineContent),
		"annotations": map[string]any{
			attestationv1.AnnotationMaterialName:      name,
			attestationv1.AnnotationMaterialType:      v1.CraftingSchema_Material_SBOM_CYCLONEDX_JSON.String(),
			attestationv1.AnnotationMaterialCAS:       inlineContent == "",
			attestationv1.AnnotationMaterialInlineCAS: inlineContent != "",
		},
	})
	s.Require().NoError(err)

	return material
}

// envelopeWithMaterials returns the attestation in testdata with its materials replaced
func (s *dispatcherTestSuite) envelopeWithMaterials(materials ...*structpb.Value) *dsse.Envelope {
	envelope, err := testEnvelope("testdata/attestation.json")
	s.Require().NoError(err)
	statement, err := chainloop.ExtractStatement(envelope)
	s.Require().NoError(err)

	statement.Predicate.Fields["materials"] = structpb.NewListValue(&structpb.ListValue{Values: materials})
	payload, err := protojson.Marshal(statement)
	s.Require().NoError(err)
	envelope.Payload = base64.StdEncoding.EncodeToString(payload)

	return envelope
}

func testEnvelope(filePath string) (*dsse.Envelope, error) {
	var envelope dsse.Envelope
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(content, &envelope)
	if err != nil {
		return nil, err
	}

	return &envelope, nil
}

func (s *dispatcherTestSuite) TestInitDispatchQueue() {
	testCasesWithError := []struct {
		name       string
		orgID      string
		workflowID string
		want       *dispatchQueue
	}{
		{
			name:       "workflow not found",
			orgID:      s.org.ID,
			workflowID: "deadbeef",
		},
		{
			name:       "workflow in another org",
			orgID:      s.emptyOrg.ID,
			workflowID: s.workflow.ID.String(),
		},
	}

	for _, tc := range testCasesWithError {
		s.Run(tc.name, func() {
			q, err := s.dispatcher.initDispatchQueue(context.TODO(), tc.orgID, tc.workflowID)
			assert.Error(s.T(), err)
			assert.Nil(s.T(), q)
		})
	}

	s.T().Run("workflow does NOT have integrations", func(t *testing.T) {
		q, err := s.dispatcher.initDispatchQueue(context.TODO(), s.org.ID, s.emptyWorkflow.ID.String())
		require.NoError(t, err)
		require.NotNil(t, q)
		assert.Len(t, q, 0)
	})

	s.T().Run("workflow does have integrations", func(t *testing.T) {
		wantAttestations := dispatchQueue{
			integrationInfoBuilder(s.ociIntegrationBackend), integrationInfoBuilder(s.containerIntegrationBackend),
			integrationInfoBuilder(s.cdxIntegrationBackend), integrationInfoBuilder(s.cdxIntegrationBackend),
		}

		s.containerIntegrationBackend.(*mockedSDK.FanOut).On("String", mock.Anything).Return("mocked-integration")
		s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("String", mock.Anything).Return("mocked-integration")
		s.ociIntegrationBackend.(*mockedSDK.FanOut).On("String", mock.Anything).Return("mocked-integration")
		q, err := s.dispatcher.initDispatchQueue(context.TODO(), s.org.ID, s.workflow.ID.String())
		require.NoError(t, err)

		// There are 4 integrations attached
		require.Len(t, q, 4)

		s.containerIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", mock.Anything).Return(true)
		s.cdxIntegrationBackend.(*mockedSDK.FanOut).On("IsSubscribedTo", mock.Anything).Return(true)

		for i, tc := range []struct{ id, subscribedMaterial string }{
			{"OCI_INTEGRATION", ""},
			{"CONTAINER_INTEGRATION", "CONTAINER_IMAGE"},
			{"SBOM_INTEGRATION", "SBOM_CYCLONEDX_JSON"},
			{"SBOM_INTEGRATION", "SBOM_CYCLONEDX_JSON"},
		} {
			assert.Equal(t, tc.id, q[i].plugin.Describe().ID)
			assert.Equal(t, wantAttestations[i].attachmentConfig, q[i].attachmentConfig)

			if tc.subscribedMaterial != "" {
				assert.True(t, q[i].plugin.IsSubscribedTo(tc.subscribedMaterial))
			}
		}
	})
}

func TestDispatcher(t *testing.T) {
	suite.Run(t, new(dispatcherTestSuite))
}

func (s *dispatcherTestSuite) SetupTest() {
	// Register three integrations
	// SBOM material integration
	ctx := context.Background()
	var err error

	s.credsWriter = creds.NewReaderWriter(s.T())
	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(s.credsWriter))

	// Create org, integration and oci repository
	s.org, err = s.Organization.CreateWithRandomName(ctx)
	assert.NoError(s.T(), err)

	// Create org, integration and oci repository
	s.emptyOrg, err = s.Organization.CreateWithRandomName(ctx)
	assert.NoError(s.T(), err)

	// Workflow
	s.workflow, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "test-workflow", OrgID: s.org.ID, Project: "test-project"})
	assert.NoError(s.T(), err)

	// Workflow
	s.emptyWorkflow, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "empty-workflow", OrgID: s.org.ID, Project: "test-project"})
	assert.NoError(s.T(), err)

	type schema struct {
		TestProperty string
	}

	fanOutSchemas := &sdk.InputSchema{Registration: schema{}, Attachment: schema{}}

	b, err := sdk.NewFanOut(
		&sdk.NewParams{
			ID:          "SBOM_INTEGRATION",
			Version:     "1.0",
			InputSchema: fanOutSchemas,
		},
		sdk.WithInputMaterial(v1.CraftingSchema_Material_SBOM_CYCLONEDX_JSON),
	)
	require.NoError(s.T(), err)
	customImplementation := s.newMock(ctx)
	customImplementation.On("Describe").Return(b.Describe())

	// Registration configuration
	config, _ := structpb.NewStruct(map[string]interface{}{"TestProperty": "testValue"})

	s.cdxIntegrationBackend = customImplementation
	s.cdxIntegration, err = s.Integration.RegisterAndSave(ctx, s.org.ID, "sbom-integration", "", s.cdxIntegrationBackend, config)
	require.NoError(s.T(), err)

	b, err = sdk.NewFanOut(
		&sdk.NewParams{
			ID:          "CONTAINER_INTEGRATION",
			Version:     "1.0",
			InputSchema: fanOutSchemas,
		},
		sdk.WithInputMaterial(v1.CraftingSchema_Material_CONTAINER_IMAGE),
	)
	require.NoError(s.T(), err)
	customImplementation = s.newMock(ctx)
	customImplementation.On("Describe").Return(b.Describe())

	s.containerIntegrationBackend = customImplementation
	s.containerIntegration, err = s.Integration.RegisterAndSave(ctx, s.org.ID, "container-integration", "", s.containerIntegrationBackend, config)
	require.NoError(s.T(), err)

	// Attestation integration
	b, err = sdk.NewFanOut(
		&sdk.NewParams{
			ID:          "OCI_INTEGRATION",
			Version:     "1.0",
			InputSchema: fanOutSchemas,
		},
	)
	require.NoError(s.T(), err)
	customImplementation = s.newMock(ctx)
	customImplementation.On("Describe").Return(b.Describe())

	s.ociIntegrationBackend = customImplementation
	s.ociIntegration, err = s.Integration.RegisterAndSave(ctx, s.org.ID, "oci-integration", "", s.ociIntegrationBackend, config)
	require.NoError(s.T(), err)

	// Attach all the integrations to the workflow
	for _, i := range []struct {
		integrationID string
		fanOut        sdk.FanOut
	}{
		// We attach the CDX integration twice
		{s.cdxIntegration.ID.String(), s.cdxIntegrationBackend},
		{s.cdxIntegration.ID.String(), s.cdxIntegrationBackend},
		{s.containerIntegration.ID.String(), s.containerIntegrationBackend},
		{s.ociIntegration.ID.String(), s.ociIntegrationBackend},
	} {
		_, err = s.Integration.AttachToWorkflow(ctx, &biz.AttachOpts{
			OrgID:             s.org.ID,
			IntegrationID:     i.integrationID,
			WorkflowID:        s.workflow.ID.String(),
			FanOutIntegration: i.fanOut,
			AttachmentConfig:  config,
		})

		require.NoError(s.T(), err)
	}

	// Register the integrations in the dispatcher
	registeredIntegrations := sdk.AvailablePlugins{
		&sdk.FanOutP{FanOut: s.cdxIntegrationBackend},
		&sdk.FanOutP{FanOut: s.containerIntegrationBackend},
		&sdk.FanOutP{FanOut: s.ociIntegrationBackend},
	}
	l := log.NewStdLogger(io.Discard)

	s.casClient = mocks.NewCASClient(s.T())
	s.dispatcher = New(s.Integration, nil, nil, s.CASMapping, nil, s.casClient, registeredIntegrations, l)
}

func (s *dispatcherTestSuite) newMock(_ context.Context) *mockedSDK.FanOut {
	customImplementation := mockedSDK.NewFanOut(s.T())
	customImplementation.On("Register", mock.Anything, mock.Anything).Return(&sdk.RegistrationResponse{Configuration: []byte("deadbeef")}, nil)
	customImplementation.On("Attach", mock.Anything, mock.Anything).Return(&sdk.AttachmentResponse{Configuration: []byte("deadbeef")}, nil)

	return customImplementation
}

// Utility struct to hold the test suite
type dispatcherTestSuite struct {
	testhelpers.UseCasesEachTestSuite
	cdxIntegration, ociIntegration, containerIntegration                      *biz.Integration
	cdxIntegrationBackend, ociIntegrationBackend, containerIntegrationBackend sdk.FanOut
	org, emptyOrg                                                             *biz.Organization
	workflow, emptyWorkflow                                                   *biz.Workflow
	dispatcher                                                                *FanOutDispatcher
	casClient                                                                 *mocks.CASClient
	credsWriter                                                               *creds.ReaderWriter
}
