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
	"path/filepath"
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/statemanager/filesystem"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAttestationEvent(t *testing.T) {
	const (
		key     = "sast-scan"
		message = "Semgrep, ruleset p/ci"
	)

	testCases := []struct {
		name string
		// initialized seeds a local attestation for the run of testRunID
		initialized bool
		// attestationID selects remote state, where the ID is the run ID
		attestationID string
		status        string
		cpErr         error
		wantErr       error
		wantErrCode   codes.Code
		wantStatus    pb.WorkflowRunEvent_Status
	}{
		{name: "started", initialized: true, status: RunEventStatusStarted, wantStatus: pb.WorkflowRunEvent_STATUS_STARTED},
		{name: "succeeded", initialized: true, status: RunEventStatusSucceeded, wantStatus: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{name: "failed", initialized: true, status: RunEventStatusFailed, wantStatus: pb.WorkflowRunEvent_STATUS_FAILED},
		{name: "canceled", initialized: true, status: RunEventStatusCanceled, wantStatus: pb.WorkflowRunEvent_STATUS_CANCELED},
		{name: "skipped", initialized: true, status: RunEventStatusSkipped, wantStatus: pb.WorkflowRunEvent_STATUS_SKIPPED},
		{name: "no attestation in progress", status: RunEventStatusStarted, wantErr: ErrAttestationNotInitialized},
		// remote state needs no local state: the control plane checks that the run is in progress
		{name: "remote state", attestationID: testRunID, status: RunEventStatusSucceeded, wantStatus: pb.WorkflowRunEvent_STATUS_SUCCEEDED},
		{
			name: "rejected by the control plane", initialized: true, status: RunEventStatusStarted,
			cpErr: status.Error(codes.InvalidArgument, "custom event key"), wantErrCode: codes.InvalidArgument, wantStatus: pb.WorkflowRunEvent_STATUS_STARTED,
		},
		{
			name: "control plane without custom events", initialized: true, status: RunEventStatusStarted,
			cpErr: status.Error(codes.Unimplemented, "unknown method"), wantErrCode: codes.Unimplemented, wantStatus: pb.WorkflowRunEvent_STATUS_STARTED,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEventsControlPlane{err: tc.cpErr}
			conn := newFakeEventsConn(t, fake)
			statePath := filepath.Join(t.TempDir(), "state.json")
			if tc.initialized {
				newLocalCrafter(t, conn, statePath)
			}

			a := NewAttestationEvent(&AttestationEventOpts{
				ActionsOpts:    &ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()},
				LocalStatePath: statePath,
			})

			st, err := ParseRunEventStatus(tc.status)
			require.NoError(t, err)
			recorded, err := a.Run(context.Background(), tc.attestationID, key, st, message, nil)
			switch {
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
				assert.False(t, recorded)
				assert.Empty(t, fake.received())
				return
			case tc.wantErrCode != codes.OK:
				require.Error(t, err)
				assert.Equal(t, tc.wantErrCode, status.Code(err))
				assert.False(t, recorded)
			default:
				require.NoError(t, err)
				assert.True(t, recorded)
			}

			got := fake.received()
			require.Len(t, got, 1)
			assert.Equal(t, testRunID, got[0].GetWorkflowRunId())
			ev := got[0].GetEvent()
			assert.Equal(t, pb.WorkflowRunEvent_TYPE_CUSTOM, ev.GetType())
			assert.Equal(t, key, ev.GetKey())
			assert.Equal(t, tc.wantStatus, ev.GetStatus())
			assert.Equal(t, message, ev.GetMessage())
			assert.Nil(t, ev.GetAttributes())
		})
	}
}

// The progress values of a custom step go in the progress of its event. Wrong values are not
// sent (spec issue-3825 R-015).
func TestAttestationEventProgress(t *testing.T) {
	testCases := []struct {
		name     string
		progress *pb.WorkflowRunEvent_Progress
		wantErr  string
	}{
		{name: "no progress"},
		{name: "progress", progress: &pb.WorkflowRunEvent_Progress{Current: 240, Total: 500}},
		{name: "progress at zero", progress: &pb.WorkflowRunEvent_Progress{Current: 0, Total: 500}},
		{name: "progress at the total", progress: &pb.WorkflowRunEvent_Progress{Current: 500, Total: 500}},
		{name: "negative current", progress: &pb.WorkflowRunEvent_Progress{Current: -1, Total: 500}, wantErr: "current"},
		{name: "zero total", progress: &pb.WorkflowRunEvent_Progress{Current: 0, Total: 0}, wantErr: "total"},
		{name: "current over total", progress: &pb.WorkflowRunEvent_Progress{Current: 501, Total: 500}, wantErr: "current must not be greater than total"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEventsControlPlane{}
			conn := newFakeEventsConn(t, fake)
			a := NewAttestationEvent(&AttestationEventOpts{ActionsOpts: &ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}})

			// remote state, so no local state is needed
			recorded, err := a.Run(context.Background(), testRunID, "classify-commits", pb.WorkflowRunEvent_STATUS_STARTED, "", tc.progress)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				assert.False(t, recorded)
				assert.Empty(t, fake.received())
				return
			}

			require.NoError(t, err)
			assert.True(t, recorded)
			got := fake.received()
			require.Len(t, got, 1)
			assert.Nil(t, got[0].GetEvent().GetAttributes())
			if tc.progress == nil {
				assert.Nil(t, got[0].GetEvent().GetProgress())
				return
			}
			p := got[0].GetEvent().GetProgress()
			require.NotNil(t, p)
			assert.Equal(t, tc.progress.GetCurrent(), p.GetCurrent())
			assert.Equal(t, tc.progress.GetTotal(), p.GetTotal())
		})
	}
}

// A dry run has no run in the control plane, so nothing is sent
func TestAttestationEventDryRun(t *testing.T) {
	fake := &fakeEventsControlPlane{}
	conn := newFakeEventsConn(t, fake)
	statePath := filepath.Join(t.TempDir(), "state.json")
	sm, err := filesystem.New(statePath)
	require.NoError(t, err)
	c, err := crafter.NewCrafter(sm, pb.NewAttestationServiceClient(conn))
	require.NoError(t, err)
	require.NoError(t, c.Init(context.Background(), &crafter.InitOpts{
		SchemaV1: &schemaapi.CraftingSchema{SchemaVersion: "v1"},
		WfInfo:   &api.WorkflowMetadata{WorkflowRunId: testRunID},
		Runner:   runners.NewGeneric(),
		DryRun:   true,
	}))

	a := NewAttestationEvent(&AttestationEventOpts{ActionsOpts: &ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}, LocalStatePath: statePath})
	recorded, err := a.Run(context.Background(), "", "sast-scan", pb.WorkflowRunEvent_STATUS_STARTED, "", nil)
	require.NoError(t, err)
	assert.False(t, recorded)
	assert.Empty(t, fake.received())
}

func TestParseRunEventStatus(t *testing.T) {
	for _, s := range RunEventStatuses {
		st, err := ParseRunEventStatus(s)
		require.NoError(t, err, s)
		assert.NotEqual(t, pb.WorkflowRunEvent_STATUS_UNSPECIFIED, st, s)
	}

	for _, s := range []string{"", "done", "STATUS_STARTED"} {
		_, err := ParseRunEventStatus(s)
		assert.ErrorContains(t, err, "invalid status", s)
	}
}
