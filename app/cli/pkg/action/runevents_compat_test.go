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
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// withoutMethods returns a copy of the service description with no handler for the given
// methods, as an older control plane that does not know them.
func withoutMethods(desc grpc.ServiceDesc, names ...string) grpc.ServiceDesc {
	drop := make(map[string]bool, len(names))
	for _, n := range names {
		drop[n] = true
	}

	methods := make([]grpc.MethodDesc, 0, len(desc.Methods))
	for _, m := range desc.Methods {
		if !drop[m.MethodName] {
			methods = append(methods, m)
		}
	}
	desc.Methods = methods

	return desc
}

// A new CLI against an older control plane never fails or panics (R-002, R-004)
func TestRunEventsAgainstOlderControlPlane(t *testing.T) {
	attSvc := &fakeEventsControlPlane{}
	runSvc := &fakeRunViewServer{status: pb.RunStatus_RUN_STATUS_INITIALIZED}

	conn := newBufConn(t, func(s *grpc.Server) {
		attDesc := withoutMethods(pb.AttestationService_ServiceDesc, "RecordEvent")
		s.RegisterService(&attDesc, attSvc)
		runDesc := withoutMethods(pb.WorkflowRunService_ServiceDesc, "GetProgress")
		s.RegisterService(&runDesc, runSvc)
	})

	t.Run("the recorder gets Unimplemented and turns off", func(t *testing.T) {
		r := newRunEventRecorder(conn, testRunID, zerolog.Nop())
		err := r.Record(context.Background(), testEvent())
		assert.Equal(t, codes.Unimplemented, status.Code(err))
		assert.NoError(t, r.Record(context.Background(), testEvent()), "no more calls after Unimplemented")
	})

	t.Run("an add completes as before", func(t *testing.T) {
		statePath := filepath.Join(t.TempDir(), "state.json")
		newLocalCrafter(t, conn, statePath)

		add, err := NewAttestationAdd(&AttestationAddOpts{
			ActionsOpts:    &ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()},
			LocalStatePath: statePath,
		})
		require.NoError(t, err)

		res, err := add.Run(context.Background(), "", "build-ref", "commit-1234", "", nil, nil, nil)
		require.NoError(t, err)
		require.Len(t, res, 1)
		assert.Equal(t, "commit-1234", res[0].Value)
	})

	t.Run("describe shows the run as before", func(t *testing.T) {
		got, err := NewWorkflowRunDescribe(&ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}).
			Run(context.Background(), &WorkflowRunDescribeOpts{RunID: testRunID})
		require.NoError(t, err)
		assert.Equal(t, testRunID, got.WorkflowRun.ID)
		assert.Nil(t, got.Events)
		assert.Nil(t, got.Progress)
	})

	assert.Empty(t, attSvc.received(), "the older control plane never got an event")
}
