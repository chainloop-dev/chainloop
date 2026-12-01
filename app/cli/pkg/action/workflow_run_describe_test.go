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

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/rs/zerolog"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/grpc"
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

// fakeRunViewServer serves View for one run, with the events and the progress it is given
type fakeRunViewServer struct {
	pb.UnimplementedWorkflowRunServiceServer
	status   pb.RunStatus
	events   []*pb.WorkflowRunEvent
	progress *pb.WorkflowRunProgress
}

func (f *fakeRunViewServer) View(context.Context, *pb.WorkflowRunServiceViewRequest) (*pb.WorkflowRunServiceViewResponse, error) {
	return &pb.WorkflowRunServiceViewResponse{Result: &pb.WorkflowRunServiceViewResponse_Result{
		WorkflowRun: &pb.WorkflowRunItem{Id: testRunID, Status: f.status, CreatedAt: timestamppb.Now()},
		Events:      f.events,
		Progress:    f.progress,
	}}, nil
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
	progress := &pb.WorkflowRunProgress{
		RequiredTotal: 2, RequiredProvided: 1,
		Materials: []*pb.WorkflowRunProgress_Material{
			{Name: testSBOM, MaterialType: testSBOMKind, Requirement: pb.WorkflowRunProgress_REQUIREMENT_REQUIRED,
				Status: pb.WorkflowRunProgress_STATUS_FAILED, LastError: "invalid CycloneDX document", FailedAttempts: 1},
			{Name: "cdx", Requirement: pb.WorkflowRunProgress_REQUIREMENT_ONE_OF_GROUP, Group: "sboms", Status: pb.WorkflowRunProgress_STATUS_PROVIDED, Value: "bom.json"},
		},
	}

	testCases := []struct {
		name         string
		server       *fakeRunViewServer
		wantEvents   int
		wantProgress *RunProgress
	}{
		{
			name:       "run in progress",
			server:     &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED, events: []*pb.WorkflowRunEvent{sbomFailed}, progress: progress},
			wantEvents: 1,
			wantProgress: &RunProgress{RequiredTotal: 2, RequiredProvided: 1, Materials: []*RunProgressMaterial{
				{Name: testSBOM, Type: testSBOMKind, Requirement: RunMaterialRequired, Status: RunMaterialFailed, LastError: "invalid CycloneDX document", FailedAttempts: 1},
				{Name: "cdx", Requirement: RunMaterialOneOfGroup, Group: "sboms", Status: RunMaterialProvided, Value: "bom.json"},
			}},
		},
		{
			name:       "expired run shows the timeline as history",
			server:     &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_EXPIRED, events: []*pb.WorkflowRunEvent{sbomFailed, expired}},
			wantEvents: 2,
		},
		{
			name:   "older control plane, with no events and no progress",
			server: &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			conn := newBufConn(t, func(s *grpc.Server) { pb.RegisterWorkflowRunServiceServer(s, tc.server) })

			got, err := NewWorkflowRunDescribe(&ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}).
				Run(context.Background(), &WorkflowRunDescribeOpts{RunID: testRunID})
			require.NoError(t, err)

			assert.Len(t, got.Events, tc.wantEvents)
			assert.Equal(t, tc.wantProgress, got.Progress)
		})
	}
}
