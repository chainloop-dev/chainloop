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

package action

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/statemanager/filesystem"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	testSBOM     = "sbom"
	testImage    = "image"
	testSBOMKind = "SBOM_CYCLONEDX_JSON"
	testSBOMKey  = "chainloop.material.sbom"
	testAttKey   = "chainloop.attestation"
	testSBOMFile = "sbom.json"
	testAttGate  = "att-gate"
	testBad      = "bad"
	testAtt      = "att"
	testCommit   = "commit-1234"
	testSBOMGate = "sbom-gate"
	testLicenses = "cdx-licenses"
)

const testRunID = "4f8d2b7e-8c1b-4b1e-9f3a-2a6f1b2c3d4e"

// fakeEventsControlPlane records the events it receives and answers with a configured error
type fakeEventsControlPlane struct {
	pb.UnimplementedAttestationServiceServer
	mu     sync.Mutex
	events []*pb.AttestationServiceRecordEventRequest
	err    error
	delay  time.Duration
}

func (f *fakeEventsControlPlane) RecordEvent(ctx context.Context, req *pb.AttestationServiceRecordEventRequest) (*pb.AttestationServiceRecordEventResponse, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, req)
	if f.err != nil {
		return nil, f.err
	}

	return &pb.AttestationServiceRecordEventResponse{}, nil
}

// GetUploadCreds answers with an inline backend, so that an add stores the material in the attestation
func (f *fakeEventsControlPlane) GetUploadCreds(context.Context, *pb.AttestationServiceGetUploadCredsRequest) (*pb.AttestationServiceGetUploadCredsResponse, error) {
	return &pb.AttestationServiceGetUploadCredsResponse{
		Result: &pb.AttestationServiceGetUploadCredsResponse_Result{Backend: &pb.CASBackendItem{Name: "inline", Provider: "INLINE", IsInline: true}},
	}, nil
}

func (f *fakeEventsControlPlane) received() []*pb.AttestationServiceRecordEventRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.AttestationServiceRecordEventRequest(nil), f.events...)
}

// newBufConn serves the registered services in process and returns a client connection
func newBufConn(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()

	l := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	register(srv)
	go func() { _ = srv.Serve(l) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return l.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)

	t.Cleanup(func() {
		conn.Close()
		srv.Stop()
	})

	return conn
}

func newFakeEventsConn(t *testing.T, fake *fakeEventsControlPlane) *grpc.ClientConn {
	return newBufConn(t, func(s *grpc.Server) { pb.RegisterAttestationServiceServer(s, fake) })
}

func testEvent() *pb.WorkflowRunEvent {
	return &pb.WorkflowRunEvent{
		Type:   pb.WorkflowRunEvent_TYPE_MATERIAL,
		Key:    testSBOMKey,
		Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
	}
}

// Each answer of the control plane, as in the table of plan step 06
func TestRunEventRecorderAnswers(t *testing.T) {
	testCases := []struct {
		name string
		err  error
		// expected code returned by Record, codes.OK for no error
		wantCode codes.Code
		// whether a second event is still sent
		wantSecondSent bool
	}{
		{name: "accepted", wantCode: codes.OK, wantSecondSent: true},
		{name: "older control plane", err: status.Error(codes.Unimplemented, "unknown method"), wantCode: codes.Unimplemented, wantSecondSent: false},
		{name: "rejected event", err: status.Error(codes.InvalidArgument, "bad key"), wantCode: codes.InvalidArgument, wantSecondSent: true},
		{name: "run not in progress", err: status.Error(codes.FailedPrecondition, "not in progress"), wantCode: codes.FailedPrecondition, wantSecondSent: true},
		{name: "network error", err: status.Error(codes.Unavailable, "down"), wantCode: codes.Unavailable, wantSecondSent: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEventsControlPlane{err: tc.err}
			r := newRunEventRecorder(newFakeEventsConn(t, fake), testRunID, zerolog.Nop())

			err := r.Record(context.Background(), testEvent())
			assert.Equal(t, tc.wantCode, status.Code(err))

			// a second call after the first answer
			err = r.Record(context.Background(), testEvent())
			if tc.wantSecondSent {
				assert.Len(t, fake.received(), 2)
				assert.Equal(t, tc.wantCode, status.Code(err))
			} else {
				assert.Len(t, fake.received(), 1, "the recorder turns off for the rest of the command")
				assert.NoError(t, err)
			}
		})
	}
}

func TestRunEventRecorderTimeout(t *testing.T) {
	fake := &fakeEventsControlPlane{delay: time.Second}
	r := newRunEventRecorder(newFakeEventsConn(t, fake), testRunID, zerolog.Nop())
	r.timeout = 50 * time.Millisecond

	start := time.Now()
	err := r.Record(context.Background(), testEvent())
	assert.Equal(t, codes.DeadlineExceeded, status.Code(err))
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestRunEventRecorderDefaultTimeout(t *testing.T) {
	r := newRunEventRecorder(nil, testRunID, zerolog.Nop())
	assert.Equal(t, 2*time.Second, r.timeout)
}

func TestRunEventRecorderSendsNothingWithoutRun(t *testing.T) {
	fake := &fakeEventsControlPlane{}
	conn := newFakeEventsConn(t, fake)

	// a dry run has no run ID
	require.NoError(t, newRunEventRecorder(conn, "", zerolog.Nop()).Record(context.Background(), testEvent()))
	// a nil recorder is safe
	var nilRecorder *runEventRecorder
	require.NoError(t, nilRecorder.Record(context.Background(), testEvent()))

	assert.Empty(t, fake.received())
}

func TestRunEventRecorderLimits(t *testing.T) {
	fake := &fakeEventsControlPlane{}
	r := newRunEventRecorder(newFakeEventsConn(t, fake), testRunID, zerolog.Nop())

	ev := testEvent()
	ev.Status = pb.WorkflowRunEvent_STATUS_FAILED
	ev.Message = strings.Repeat("é", 1000) // 2000 bytes
	ev.Attributes = &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{
		Name: testSBOM, Value: strings.Repeat("v", 300),
	}}
	require.NoError(t, r.Record(context.Background(), ev))

	got := fake.received()
	require.Len(t, got, 1)
	assert.Equal(t, testRunID, got[0].GetWorkflowRunId())
	msg := got[0].GetEvent().GetMessage()
	assert.LessOrEqual(t, len(msg), 1024)
	assert.Equal(t, strings.Repeat("é", 512), msg, "the cut keeps whole characters")
	assert.Len(t, got[0].GetEvent().GetMaterial().GetValue(), 256)
}

// An archive add records one event for each material up to 20 materials, and one summary
// event above. Both record the EVIDENCE material that stores the archive itself.
func TestAttestationAddArchiveEvents(t *testing.T) {
	sbom, err := os.ReadFile("../../../../pkg/attestation/crafter/materials/testdata/sbom.cyclonedx-1.5.json")
	require.NoError(t, err)

	testCases := []struct {
		name        string
		entries     int
		wantEvents  int
		wantSummary bool
	}{
		{name: "small archive", entries: 3, wantEvents: 3 + 1},
		{name: "archive at the limit", entries: 20, wantEvents: 20 + 1},
		{name: "archive above the limit", entries: 25, wantEvents: 1 + 1, wantSummary: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEventsControlPlane{}
			conn := newFakeEventsConn(t, fake)
			statePath := filepath.Join(t.TempDir(), "state.json")
			newLocalCrafter(t, conn, statePath)

			files := make(map[string]string, tc.entries)
			for i := range tc.entries {
				files[fmt.Sprintf("sbom-%02d.json", i)] = string(sbom)
			}
			zipPath := filepath.Join(t.TempDir(), "sboms.zip")
			writeZipWithFiles(t, zipPath, files)

			add, err := NewAttestationAdd(&AttestationAddOpts{
				ActionsOpts:    &ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()},
				LocalStatePath: statePath,
			})
			require.NoError(t, err)

			res, err := add.Run(context.Background(), "", "sboms", zipPath, testSBOMKind, nil, nil, nil)
			require.NoError(t, err)
			require.Len(t, res, tc.entries)

			got := fake.received()
			require.Len(t, got, tc.wantEvents)

			// the archive event comes last, for the EVIDENCE material of the archive
			archive := got[len(got)-1].GetEvent()
			assert.Equal(t, "chainloop.material.sboms-archive", archive.GetKey())
			assert.Equal(t, "EVIDENCE", archive.GetMaterial().GetMaterialType())
			assert.Empty(t, archive.GetMessage())

			first := got[0].GetEvent()
			if tc.wantSummary {
				assert.Equal(t, "chainloop.material.sboms", first.GetKey())
				assert.Equal(t, fmt.Sprintf("%d materials from the archive", tc.entries), first.GetMessage())
				return
			}
			assert.Empty(t, first.GetMessage())
			assert.Equal(t, testSBOMKind, first.GetMaterial().GetMaterialType())
		})
	}
}

// A large archive add records one summary event, with the sum of the policy counts
func TestArchiveAddedEvent(t *testing.T) {
	conn := newFakeEventsConn(t, &fakeEventsControlPlane{})
	c := newLocalCrafter(t, conn, filepath.Join(t.TempDir(), "state.json"))
	violation := []*api.PolicyEvaluation_Violation{{Message: testBad}}
	c.CraftingState.Attestation.PolicyEvaluations = []*api.PolicyEvaluation{
		{Name: "cdx-fresh", MaterialName: "sbom-1"},
		{Name: testLicenses, MaterialName: "sbom-2", Violations: violation},
		{Name: testLicenses, MaterialName: "sbom-3", Violations: violation},
	}

	results := make([]*AttestationStatusMaterial, 0, 25)
	for i := range 25 {
		results = append(results, &AttestationStatusMaterial{Material: &Material{Name: fmt.Sprintf("sbom-%d", i)}})
	}

	testCases := []struct {
		name     string
		flagName string
		wantKey  string
	}{
		{name: "with --name", flagName: "sboms", wantKey: "chainloop.material.sboms"},
		{name: "with no --name, the archive file name", wantKey: "chainloop.material.bundle"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ev := archiveAddedEvent(c, tc.flagName, testSBOMKind, "/tmp/out/bundle.zip", results)

			assert.Equal(t, tc.wantKey, ev.GetKey())
			assert.Equal(t, pb.WorkflowRunEvent_STATUS_SUCCEEDED, ev.GetStatus())
			assert.Equal(t, "25 materials from the archive", ev.GetMessage())
			m := ev.GetMaterial()
			assert.Equal(t, "/tmp/out/bundle.zip", m.GetValue(), "the path does not exist, so the value is kept")
			assert.Equal(t, testSBOMKind, m.GetMaterialType())
			assert.Equal(t, int32(3), m.GetPolicies().GetEvaluated())
			assert.Equal(t, int32(1), m.GetPolicies().GetPassed())
			assert.Equal(t, int32(2), m.GetPolicies().GetViolated())
			assert.Equal(t, []string{testLicenses}, m.GetPolicies().GetViolatedPolicies(), "each policy once")
		})
	}
}

// The recorder keeps the policy name lists within the limit of the control plane
func TestRunEventRecorderCapsPolicyNames(t *testing.T) {
	names := make([]string, 150)
	for i := range names {
		names[i] = testAttGate
	}

	fake := &fakeEventsControlPlane{}
	r := newRunEventRecorder(newFakeEventsConn(t, fake), testRunID, zerolog.Nop())
	require.NoError(t, r.Record(context.Background(), &pb.WorkflowRunEvent{
		Type: pb.WorkflowRunEvent_TYPE_PUSH, Key: "chainloop.push", Status: pb.WorkflowRunEvent_STATUS_FAILED,
		Attributes: &pb.WorkflowRunEvent_Push{Push: &pb.WorkflowRunEvent_PushAttributes{
			Policies:         &pb.WorkflowRunEvent_PolicyCounts{Violated: 150, ViolatedPolicies: names},
			BlockingPolicies: names,
		}},
	}))

	got := fake.received()
	require.Len(t, got, 1)
	push := got[0].GetEvent().GetPush()
	assert.Len(t, push.GetBlockingPolicies(), 100)
	assert.Len(t, push.GetPolicies().GetViolatedPolicies(), 100)
	assert.Equal(t, int32(150), push.GetPolicies().GetViolated(), "the counts stay complete")
}

// The gate rule of the push: a gated policy with a violation that is not suppressed
func TestBlockingPolicies(t *testing.T) {
	violation := []*PolicyViolation{{Message: testBad}}
	suppressed := []*PolicyViolation{{Message: "not affected", Suppress: true}}

	testCases := []struct {
		name        string
		evaluations map[string][]*PolicyEvaluation
		want        []string
	}{
		{name: "no gate", evaluations: map[string][]*PolicyEvaluation{testAtt: {{Name: "advisory", Violations: violation}}}},
		{
			name: "gated policies with violations, sorted",
			evaluations: map[string][]*PolicyEvaluation{
				testSBOM: {{Name: testSBOMGate, Gate: true, Violations: violation}},
				testAtt:  {{Name: testAttGate, Gate: true, Violations: violation}, {Name: "ok", Gate: true}},
			},
			want: []string{testAttGate, testSBOMGate},
		},
		{
			name: "same policy on two materials, once",
			evaluations: map[string][]*PolicyEvaluation{
				testSBOM:  {{Name: testSBOMGate, Gate: true, Violations: violation}},
				testImage: {{Name: testSBOMGate, Gate: true, Violations: violation}},
			},
			want: []string{testSBOMGate},
		},
		{name: "suppressed violations only", evaluations: map[string][]*PolicyEvaluation{testAtt: {{Name: testAttGate, Gate: true, Violations: suppressed}}}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, BlockingPolicies(tc.evaluations))
		})
	}
}

// The push records its event before the store: failed when a gate blocks it, succeeded
// when the gate is bypassed, and nothing in a dry run
func TestRecordPushEvent(t *testing.T) {
	gated := map[string][]*PolicyEvaluation{testAtt: {{Name: testAttGate, Gate: true, Violations: []*PolicyViolation{{Message: testBad}}}}}
	runState := &api.CraftingState{Attestation: &api.Attestation{Workflow: &api.WorkflowMetadata{WorkflowRunId: testRunID}}}
	dryRunState := &api.CraftingState{DryRun: true, Attestation: runState.GetAttestation()}

	testCases := []struct {
		name         string
		state        *api.CraftingState
		bypass       bool
		wantSent     bool
		wantStatus   pb.WorkflowRunEvent_Status
		wantBlocking []string
	}{
		{name: "blocked push", state: runState, wantSent: true, wantStatus: pb.WorkflowRunEvent_STATUS_FAILED, wantBlocking: []string{testAttGate}},
		{name: "bypassed gate", state: runState, bypass: true, wantSent: true, wantStatus: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{name: "dry run", state: dryRunState},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEventsControlPlane{}
			events := newRunEventRecorderFromState(newFakeEventsConn(t, fake), tc.state, zerolog.Nop())

			recordPushEvent(context.Background(), events, tc.state, gated, tc.bypass)

			got := fake.received()
			if !tc.wantSent {
				assert.Empty(t, got)
				return
			}

			require.Len(t, got, 1)
			ev := got[0].GetEvent()
			assert.Equal(t, "chainloop.push", ev.GetKey())
			assert.Equal(t, tc.wantStatus, ev.GetStatus())
			assert.Equal(t, tc.wantBlocking, ev.GetPush().GetBlockingPolicies())
		})
	}
}

func TestPushEvent(t *testing.T) {
	state := &api.CraftingState{Attestation: &api.Attestation{PolicyEvaluations: []*api.PolicyEvaluation{
		{Name: testAttGate, Gate: true, Violations: []*api.PolicyEvaluation_Violation{{Message: testBad}}},
		{Name: "sbom-policy", MaterialName: testSBOM},
	}}}

	testCases := []struct {
		name       string
		blocking   []string
		wantStatus pb.WorkflowRunEvent_Status
	}{
		{name: "not blocked, or bypassed", wantStatus: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{name: "blocked by a gate", blocking: []string{testAttGate}, wantStatus: pb.WorkflowRunEvent_STATUS_FAILED},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ev := pushEvent(state, tc.blocking)

			assert.Equal(t, "chainloop.push", ev.GetKey())
			assert.Equal(t, pb.WorkflowRunEvent_TYPE_PUSH, ev.GetType())
			assert.Equal(t, tc.wantStatus, ev.GetStatus())
			assert.Equal(t, tc.blocking, ev.GetPush().GetBlockingPolicies())
			if tc.blocking != nil {
				assert.Contains(t, ev.GetMessage(), testAttGate)
			} else {
				assert.Empty(t, ev.GetMessage())
			}
			// the counts cover the attestation policies only, material policies are in material events
			assert.Equal(t, int32(1), ev.GetPush().GetPolicies().GetEvaluated())
		})
	}
}

func TestPolicyCounts(t *testing.T) {
	violation := []*api.PolicyEvaluation_Violation{{Message: testBad}}
	suppressed := []*api.PolicyEvaluation_Violation{{Message: "not affected", Suppress: true}}
	state := &api.CraftingState{Attestation: &api.Attestation{PolicyEvaluations: []*api.PolicyEvaluation{
		{Name: "att-pass"},
		{Name: "att-violated", Violations: violation},
		{Name: "sbom-pass", MaterialName: testSBOM},
		{Name: "sbom-skipped", MaterialName: testSBOM, Skipped: true},
		{Name: "sbom-violated", MaterialName: testSBOM, Violations: violation},
		{Name: "sbom-suppressed", MaterialName: testSBOM, Violations: suppressed},
	}}}

	testCases := []struct {
		name     string
		material string
		want     *pb.WorkflowRunEvent_PolicyCounts
	}{
		{
			name: "attestation policies",
			want: &pb.WorkflowRunEvent_PolicyCounts{Evaluated: 2, Passed: 1, Violated: 1, ViolatedPolicies: []string{"att-violated"}},
		},
		{
			name:     "material policies",
			material: testSBOM,
			want:     &pb.WorkflowRunEvent_PolicyCounts{Evaluated: 4, Passed: 2, Violated: 1, Skipped: 1, ViolatedPolicies: []string{"sbom-violated"}},
		},
		{
			name:     "material with no policies",
			material: testImage,
			want:     &pb.WorkflowRunEvent_PolicyCounts{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, policyCounts(state, tc.material))
		})
	}
}

// newLocalCrafter initializes a crafter with local state for the run of testRunID
func newLocalCrafter(t *testing.T, conn *grpc.ClientConn, statePath string) *crafter.Crafter {
	t.Helper()

	sm, err := filesystem.New(statePath)
	require.NoError(t, err)
	c, err := crafter.NewCrafter(sm, pb.NewAttestationServiceClient(conn))
	require.NoError(t, err)
	require.NoError(t, c.Init(context.Background(), &crafter.InitOpts{
		SchemaV1: &schemaapi.CraftingSchema{SchemaVersion: "v1", Materials: []*schemaapi.CraftingSchema_Material{
			{Name: "build-ref", Type: schemaapi.CraftingSchema_Material_STRING},
		}},
		WfInfo: &api.WorkflowMetadata{WorkflowRunId: testRunID, ContractName: "build-contract", SchemaRevision: "3"},
		Runner: runners.NewGeneric(),
	}))

	return c
}

// Automatic events hold only safe data (R-005): no environment variables, no annotations
func TestMaterialEventHoldsOnlySafeData(t *testing.T) {
	const (
		secretEnvValue  = "env-secret-value"
		annotationValue = "annotation-secret-value"
	)
	t.Setenv("SOME_ENV_VAR", secretEnvValue)

	conn := newFakeEventsConn(t, &fakeEventsControlPlane{})
	c := newLocalCrafter(t, conn, filepath.Join(t.TempDir(), "state.json"))
	c.CraftingState.Attestation.EnvVars = map[string]string{"SOME_ENV_VAR": secretEnvValue}

	mt, err := c.AddMaterialFromContract(context.Background(), "", "build-ref", testCommit, nil, map[string]string{"owner": annotationValue})
	require.NoError(t, err)
	res, err := attMaterialToAction(mt)
	require.NoError(t, err)

	events := []*pb.WorkflowRunEvent{
		materialAddedEvent(c, res, false),
		attestationStartedEvent(c.CraftingState.CraftingState, true, "v1.2.3"),
		pushEvent(c.CraftingState.CraftingState, nil),
	}

	for _, ev := range events {
		raw, err := protojson.Marshal(ev)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), secretEnvValue)
		assert.NotContains(t, string(raw), annotationValue)
	}

	m := events[0].GetMaterial()
	assert.Equal(t, "chainloop.material.build-ref", events[0].GetKey())
	assert.Equal(t, testCommit, m.GetValue())
	assert.Equal(t, "STRING", m.GetMaterialType())
	assert.True(t, m.GetInContract())
	assert.NotEmpty(t, m.GetDigest())

	att := events[1].GetAttestation()
	assert.Equal(t, "build-contract", att.GetContractName())
	assert.Equal(t, int32(3), att.GetContractRevision())
	assert.True(t, att.GetRemoteState())
	assert.Equal(t, "v1.2.3", att.GetCliVersion())
}

// A failed send never changes the result of an add (R-002), and the add records its events
func TestAttestationAddRecordsEvents(t *testing.T) {
	testCases := []struct {
		name      string
		eventErr  error
		value     string
		kind      string
		wantErr   bool
		wantEvent pb.WorkflowRunEvent_Status
	}{
		{name: "add succeeds", value: testCommit, wantEvent: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{name: "add succeeds, event rejected", value: testCommit, eventErr: status.Error(codes.FailedPrecondition, "not in progress"), wantEvent: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{name: "add succeeds, older control plane", value: testCommit, eventErr: status.Error(codes.Unimplemented, "unknown method"), wantEvent: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{name: "add fails", value: "/does/not/exist.json", kind: testSBOMKind, wantErr: true, wantEvent: pb.WorkflowRunEvent_STATUS_FAILED},
		{name: "add fails, event fails", value: "/does/not/exist.json", kind: testSBOMKind, eventErr: status.Error(codes.Unavailable, "down"), wantErr: true, wantEvent: pb.WorkflowRunEvent_STATUS_FAILED},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEventsControlPlane{err: tc.eventErr}
			conn := newFakeEventsConn(t, fake)
			statePath := filepath.Join(t.TempDir(), "state.json")
			newLocalCrafter(t, conn, statePath)

			add, err := NewAttestationAdd(&AttestationAddOpts{
				ActionsOpts:    &ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()},
				LocalStatePath: statePath,
			})
			require.NoError(t, err)

			name := "build-ref"
			if tc.kind != "" {
				name = testSBOM
			}
			res, err := add.Run(context.Background(), "", name, tc.value, tc.kind, nil, nil, nil)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Len(t, res, 1)
				assert.Equal(t, tc.value, res[0].Value)
			}

			got := fake.received()
			require.Len(t, got, 1)
			ev := got[0].GetEvent()
			assert.Equal(t, "chainloop.material."+name, ev.GetKey())
			assert.Equal(t, tc.wantEvent, ev.GetStatus())
			if tc.wantErr {
				assert.NotEmpty(t, ev.GetMessage(), "a failed add keeps its error text")
			} else {
				assert.Empty(t, ev.GetMessage())
			}
		})
	}
}
