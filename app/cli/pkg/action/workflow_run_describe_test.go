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
	"encoding/json"
	"os"
	"testing"
	"time"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/rs/zerolog"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type WorkflowRunDescribeTestSuite struct {
	suite.Suite
}

func TestWorkflowRunDescribe(t *testing.T) {
	suite.Run(t, new(WorkflowRunDescribeTestSuite))
}

func (s *WorkflowRunDescribeTestSuite) SetupTest() {

}

func (s *WorkflowRunDescribeTestSuite) TestVerifyEnvelope() {
	s.Run("fails if no key or cert is provided", func() {
		err := verifyEnvelope(context.TODO(), nil, &WorkflowRunDescribeOpts{})
		s.Error(err, "no public key or cert path specified")
	})

	s.Run("verifies when signed with cosign", func() {
		envelope, err := readEnvelope("testdata/cosign-attestation.json")
		s.Require().NoError(err)
		err = verifyEnvelope(context.TODO(), envelope, &WorkflowRunDescribeOpts{PublicKeyRef: "testdata/cosign.pub"})
		s.NoError(err)
	})

	s.Run("verifies when signed with certificate", func() {
		envelope, err := readEnvelope("testdata/cert-attestation.json")
		s.Require().NoError(err)
		err = verifyEnvelope(context.TODO(), envelope, &WorkflowRunDescribeOpts{
			CertPath:      "testdata/cert.pem",
			CertChainPath: "testdata/ca.pub",
		})
		s.NoError(err)
	})
}

func readEnvelope(path string) (*dsse.Envelope, error) {
	f, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var envelope dsse.Envelope
	err = json.Unmarshal(f, &envelope)
	if err != nil {
		return nil, err
	}
	return &envelope, nil
}

func TestPBPolicyEvaluationsRefToAction(t *testing.T) {
	const digest = "sha256:abc123"

	testCases := []struct {
		name string
		in   *pb.PolicyEvaluationsRef
		want *PolicyEvaluationsRef
	}{
		{
			name: "no reference",
		},
		{
			name: "inlined evaluations carry no reason",
			in: &pb.PolicyEvaluationsRef{
				Digest:    digest,
				SizeBytes: 2048,
				MediaType: "application/vnd.chainloop.policy-evaluations.v1+json",
				Inlined:   true,
			},
			want: &PolicyEvaluationsRef{
				Digest:    digest,
				SizeBytes: 2048,
				MediaType: "application/vnd.chainloop.policy-evaluations.v1+json",
				Inlined:   true,
			},
		},
		{
			name: "oversized bundle",
			in: &pb.PolicyEvaluationsRef{
				Digest:    digest,
				SizeBytes: 64 * 1024 * 1024,
				Reason:    pb.PolicyEvaluationsRef_REASON_TOO_LARGE,
			},
			want: &PolicyEvaluationsRef{
				Digest:    digest,
				SizeBytes: 64 * 1024 * 1024,
				Reason:    PolicyEvaluationsRefReasonTooLarge,
			},
		},
		{
			name: "unavailable bundle",
			in: &pb.PolicyEvaluationsRef{
				Digest: digest,
				Reason: pb.PolicyEvaluationsRef_REASON_UNAVAILABLE,
			},
			want: &PolicyEvaluationsRef{
				Digest: digest,
				Reason: PolicyEvaluationsRefReasonUnavailable,
			},
		},
		{
			name: "an unspecified reason without inlining stays conservative",
			in: &pb.PolicyEvaluationsRef{
				Digest: digest,
			},
			want: &PolicyEvaluationsRef{
				Digest: digest,
				Reason: PolicyEvaluationsRefReasonUnavailable,
			},
		},
		{
			name: "an unknown reason alongside inlining does not fabricate a failure",
			in: &pb.PolicyEvaluationsRef{
				Digest:  digest,
				Reason:  pb.PolicyEvaluationsRef_Reason(99),
				Inlined: true,
			},
			want: &PolicyEvaluationsRef{
				Digest:  digest,
				Inlined: true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, pbPolicyEvaluationsRefToAction(tc.in))
		})
	}
}

func materialRunEvent(at time.Time, name, status, message string) *RunEvent {
	return &RunEvent{
		CreatedAt: &at, Type: "material", Key: "chainloop.material." + name, Status: status, Message: message,
		Material: &RunEventMaterial{Name: name, MaterialType: testSBOMKind, Value: name + ".json"},
	}
}

func TestBuildRunProgress(t *testing.T) {
	start := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	now := start.Add(5*time.Minute + 45*time.Second)
	contract := []*schemaapi.CraftingSchema_Material{
		{Name: testSBOM, Type: schemaapi.CraftingSchema_Material_SBOM_CYCLONEDX_JSON},
		{Name: testImage, Type: schemaapi.CraftingSchema_Material_CONTAINER_IMAGE},
		{Name: "sast-report", Type: schemaapi.CraftingSchema_Material_SARIF, Optional: true},
	}
	started := &RunEvent{CreatedAt: &start, Type: "attestation", Key: testAttKey, Status: "started"}

	testCases := []struct {
		name   string
		events []*RunEvent
		// expected state of each material, by name
		want             map[string]RunProgressMaterial
		wantRequired     [2]int // provided, total
		wantStepDuration map[string]time.Duration
	}{
		{
			name: "failed add shows the material as missing with the error",
			events: []*RunEvent{
				started,
				materialRunEvent(start.Add(3*time.Minute), testSBOM, "failed", "invalid CycloneDX document"),
			},
			want: map[string]RunProgressMaterial{
				testSBOM:      {Required: true, InContract: true, Provided: false, FailedAdds: 1, Error: "invalid CycloneDX document"},
				testImage:     {Required: true, InContract: true},
				"sast-report": {InContract: true},
			},
			wantRequired:     [2]int{0, 2},
			wantStepDuration: map[string]time.Duration{testAttKey: 5*time.Minute + 45*time.Second},
		},
		{
			name: "failed then repeated add shows the material as provided",
			events: []*RunEvent{
				started,
				materialRunEvent(start.Add(3*time.Minute), testSBOM, "failed", "invalid CycloneDX document"),
				materialRunEvent(start.Add(4*time.Minute), testSBOM, "succeeded", ""),
			},
			want: map[string]RunProgressMaterial{
				testSBOM:  {Required: true, InContract: true, Provided: true, FailedAdds: 1, Value: testSBOMFile},
				testImage: {Required: true, InContract: true},
			},
			wantRequired:     [2]int{1, 2},
			wantStepDuration: map[string]time.Duration{testSBOMKey: time.Minute},
		},
		{
			name: "material not in the contract",
			events: []*RunEvent{
				started,
				materialRunEvent(start.Add(time.Minute), "build-log", "succeeded", ""),
			},
			want: map[string]RunProgressMaterial{
				"build-log": {InContract: false, Provided: true, Value: "build-log.json"},
				testSBOM:    {Required: true, InContract: true},
			},
			wantRequired: [2]int{0, 2},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRunProgress(contract, tc.events, now)

			byName := make(map[string]*RunProgressMaterial)
			for _, m := range got.Materials {
				byName[m.Name] = m
			}

			for name, want := range tc.want {
				m, ok := byName[name]
				require.True(t, ok, "material %q", name)
				assert.Equal(t, want.Required, m.Required, "required %q", name)
				assert.Equal(t, want.InContract, m.InContract, "in contract %q", name)
				assert.Equal(t, want.Provided, m.Provided, "provided %q", name)
				assert.Equal(t, want.FailedAdds, m.FailedAdds, "failed adds %q", name)
				assert.Equal(t, want.Error, m.Error, "error %q", name)
				assert.Equal(t, want.Value, m.Value, "value %q", name)
			}

			assert.Equal(t, tc.wantRequired[0], got.RequiredProvided)
			assert.Equal(t, tc.wantRequired[1], got.RequiredTotal)

			for key, d := range tc.wantStepDuration {
				var found bool
				for _, s := range got.Steps {
					if s.Key == key {
						found = true
						assert.Equal(t, d, s.Duration, "duration of %q", key)
					}
				}
				assert.True(t, found, "step %q", key)
			}
		})
	}
}

// A group counts once as required, and is provided when any member is
func TestBuildRunProgressGroups(t *testing.T) {
	now := time.Now()
	contract := []*schemaapi.CraftingSchema_Material{
		{Name: testImage, Type: schemaapi.CraftingSchema_Material_CONTAINER_IMAGE},
		{Name: "cdx", Type: schemaapi.CraftingSchema_Material_SBOM_CYCLONEDX_JSON, Group: testSBOM},
		{Name: "spdx", Type: schemaapi.CraftingSchema_Material_SBOM_SPDX_JSON, Group: testSBOM},
	}

	testCases := []struct {
		name         string
		events       []*RunEvent
		wantProvided int
	}{
		{name: "no member provided", wantProvided: 0},
		{name: "one member provided", events: []*RunEvent{materialRunEvent(now, "spdx", "succeeded", "")}, wantProvided: 1},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRunProgress(contract, tc.events, now)
			assert.Equal(t, 2, got.RequiredTotal, "image, and the sbom group once")
			assert.Equal(t, tc.wantProvided, got.RequiredProvided)
			assert.Equal(t, testSBOM, got.Materials[1].Group)
			assert.False(t, got.Materials[1].Required)
		})
	}
}

// The attestation policy results come from the started event, then from the closing event
// of the stored attestation
func TestBuildRunProgressAttestationPolicies(t *testing.T) {
	now := time.Now()
	initCounts := &RunEventPolicyCount{Evaluated: 2, Passed: 2}
	storedCounts := &RunEventPolicyCount{Evaluated: 3, Passed: 2, Violated: 1}
	started := &RunEvent{CreatedAt: &now, Key: testAttKey, Status: "started", Attestation: &RunEventAttestation{Policies: initCounts}}
	stored := &RunEvent{CreatedAt: &now, Key: testAttKey, Status: "succeeded",
		Attestation: &RunEventAttestation{Policies: storedCounts, BlockingPolicies: []string{"gate"}}}
	expired := &RunEvent{CreatedAt: &now, Key: testAttKey, Status: "failed", Message: "expired"}

	assert.Equal(t, initCounts, buildRunProgress(nil, []*RunEvent{started}, now).AttestationPolicies)
	assert.Equal(t, storedCounts, buildRunProgress(nil, []*RunEvent{started, stored}, now).AttestationPolicies)
	assert.Equal(t, initCounts, buildRunProgress(nil, []*RunEvent{started, expired}, now).AttestationPolicies)
}

// fakeRunViewServer serves View for one run, and ListEvents with a configured answer
type fakeRunViewServer struct {
	pb.UnimplementedWorkflowRunServiceServer
	status    pb.RunStatus
	events    []*pb.WorkflowRunEvent
	eventsErr error
}

func (f *fakeRunViewServer) View(context.Context, *pb.WorkflowRunServiceViewRequest) (*pb.WorkflowRunServiceViewResponse, error) {
	return &pb.WorkflowRunServiceViewResponse{Result: &pb.WorkflowRunServiceViewResponse_Result{
		WorkflowRun: &pb.WorkflowRunItem{
			Id: testRunID, Status: f.status, CreatedAt: timestamppb.Now(),
			ContractVersion: &pb.WorkflowContractVersionItem{
				//nolint:staticcheck // the V1 body is the fallback that describe reads
				Contract: &pb.WorkflowContractVersionItem_V1{V1: &schemaapi.CraftingSchema{Materials: []*schemaapi.CraftingSchema_Material{
					{Name: testSBOM, Type: schemaapi.CraftingSchema_Material_SBOM_CYCLONEDX_JSON},
				}}},
			},
		},
	}}, nil
}

func (f *fakeRunViewServer) ListEvents(context.Context, *pb.WorkflowRunServiceListEventsRequest) (*pb.WorkflowRunServiceListEventsResponse, error) {
	if f.eventsErr != nil {
		return nil, f.eventsErr
	}

	return &pb.WorkflowRunServiceListEventsResponse{Events: f.events}, nil
}

func TestWorkflowRunDescribeEvents(t *testing.T) {
	sbomFailed := &pb.WorkflowRunEvent{
		Id: "1", CreatedAt: timestamppb.Now(), Source: pb.WorkflowRunEvent_SOURCE_CLI, Type: pb.WorkflowRunEvent_TYPE_MATERIAL,
		Key: testSBOMKey, Status: pb.WorkflowRunEvent_STATUS_FAILED, Message: "invalid CycloneDX document",
		Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{Name: testSBOM, InContract: true}},
	}
	expired := &pb.WorkflowRunEvent{
		Id: "2", CreatedAt: timestamppb.Now(), Source: pb.WorkflowRunEvent_SOURCE_CONTROL_PLANE, Type: pb.WorkflowRunEvent_TYPE_ATTESTATION,
		Key: testAttKey, Status: pb.WorkflowRunEvent_STATUS_FAILED, Message: "expired",
	}

	testCases := []struct {
		name         string
		server       *fakeRunViewServer
		wantEvents   int
		wantProgress bool
	}{
		{
			name:         "run in progress",
			server:       &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED, events: []*pb.WorkflowRunEvent{sbomFailed}},
			wantEvents:   1,
			wantProgress: true,
		},
		{
			name:       "expired run shows the timeline as history",
			server:     &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_EXPIRED, events: []*pb.WorkflowRunEvent{sbomFailed, expired}},
			wantEvents: 2,
		},
		{
			name:   "run in progress with no events, as from an older CLI",
			server: &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED},
		},
		{
			name:   "older control plane",
			server: &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED, eventsErr: status.Error(codes.Unimplemented, "unknown method")},
		},
		{
			name:   "other error",
			server: &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED, eventsErr: status.Error(codes.Internal, "boom")},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			conn := newBufConn(t, func(s *grpc.Server) { pb.RegisterWorkflowRunServiceServer(s, tc.server) })

			got, err := NewWorkflowRunDescribe(&ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}).
				Run(context.Background(), &WorkflowRunDescribeOpts{RunID: testRunID})
			require.NoError(t, err, "describe never fails because of events")

			assert.Len(t, got.Events, tc.wantEvents)
			if !tc.wantProgress {
				assert.Nil(t, got.Progress)
				return
			}

			require.NotNil(t, got.Progress)
			require.Len(t, got.Progress.Materials, 1)
			sbom := got.Progress.Materials[0]
			assert.False(t, sbom.Provided)
			assert.Equal(t, "invalid CycloneDX document", sbom.Error)
		})
	}
}
