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

package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// eventsControlPlane records the custom events it receives and answers with err
type eventsControlPlane struct {
	pb.UnimplementedAttestationServiceServer
	mu     sync.Mutex
	events []*pb.AttestationServiceRecordEventRequest
	err    error
}

func (f *eventsControlPlane) RecordEvent(_ context.Context, req *pb.AttestationServiceRecordEventRequest) (*pb.AttestationServiceRecordEventResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, req)
	if f.err != nil {
		return nil, f.err
	}
	return &pb.AttestationServiceRecordEventResponse{}, nil
}

func (f *eventsControlPlane) received() []*pb.AttestationServiceRecordEventRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.AttestationServiceRecordEventRequest(nil), f.events...)
}

// chainloop attestation event fails like the other attestation commands (spec issue-3825 R-014).
// A wrong call is a usage error. A failure to record the event is a graceful error, so
// --graceful-exit can turn it into exit 0. The command has no --name flag, so a call with it
// fails as an unknown flag (spec issue-3878 R-003).
func TestAttestationEventCmd(t *testing.T) {
	const (
		runID         = "4f8d2b7e-8c1b-4b1e-9f3a-2a6f1b2c3d4e"
		stepFlag      = "--step"
		statusFlag    = "--status"
		started       = "started"
		sastScan      = "sast-scan"
		invalidKey    = "it must contain only letters, digits, _ and -, up to 64 characters"
		currentFlag   = "--current"
		totalFlag     = "--total"
		eventRecorded = "event recorded"
		bothFlags     = "if any flags in the group [current total] are set they must all be set"
	)
	// remote selects remote state, so no local state is needed
	remote := func(args ...string) []string { return append(args, "--attestation-id", runID) }

	testCases := []struct {
		name     string
		args     []string
		cpErr    error
		wantSent bool
		// wantProgress is the current and total of the sent event, nil for no progress
		wantProgress []int64
		wantInfo     string
		wantErr      string
		wantGraceful bool
	}{
		{
			name: "recorded", args: remote(stepFlag, sastScan, statusFlag, started, "--message", "Semgrep"),
			wantSent: true, wantInfo: eventRecorded,
		},
		{name: "skipped", args: remote(stepFlag, sastScan, statusFlag, "skipped"), wantSent: true, wantInfo: eventRecorded},
		// a failure to record the event is a graceful error, as in the other attestation commands
		{
			name: "rejected by the control plane", args: remote(stepFlag, sastScan, statusFlag, started),
			cpErr: status.Error(codes.InvalidArgument, "too many events"), wantSent: true,
			wantErr: "too many events", wantGraceful: true,
		},
		{
			name: "control plane without custom events", args: remote(stepFlag, sastScan, statusFlag, started),
			cpErr: status.Error(codes.Unimplemented, "unknown method"), wantSent: true,
			wantErr: "unknown method", wantGraceful: true,
		},
		{
			name: "no attestation in progress", args: []string{stepFlag, sastScan, statusFlag, started},
			wantErr: "not yet initialized", wantGraceful: true,
		},
		// a wrong call is a usage error, as in the other commands
		{name: "invalid status", args: remote(stepFlag, sastScan, statusFlag, "done"), wantErr: `invalid status "done", valid options are`},
		{name: "missing status", args: remote(stepFlag, sastScan), wantErr: `required flag(s) "status" not set`},
		{name: "missing step", args: remote(statusFlag, started), wantErr: `required flag(s) "step" not set`},
		{name: "missing step and status", args: remote(), wantErr: `required flag(s) "status", "step" not set`},
		{name: "invalid step", args: remote(stepFlag, "sast.scan", statusFlag, started), wantErr: `invalid step "sast.scan", ` + invalidKey},
		{name: "step too long", args: remote(stepFlag, strings.Repeat("a", 65), statusFlag, started), wantErr: invalidKey},
		{name: "the removed --name flag", args: remote("--name", sastScan, statusFlag, started), wantErr: "unknown flag: --name"},
		{name: "positional argument", args: remote(sastScan, stepFlag, sastScan, statusFlag, started), wantErr: `unknown command "sast-scan"`},
		{
			name: "progress", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "240", totalFlag, "500"),
			wantSent: true, wantProgress: []int64{240, 500}, wantInfo: eventRecorded,
		},
		{
			name: "progress at zero", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "0", totalFlag, "500"),
			wantSent: true, wantProgress: []int64{0, 500}, wantInfo: eventRecorded,
		},
		// a wrong progress is a usage error too
		{name: "empty current and total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag+"=", totalFlag+"="), wantErr: `invalid argument "" for "--current"`},
		{name: "current with no total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "240"), wantErr: bothFlags},
		{name: "total with no current", args: remote(stepFlag, sastScan, statusFlag, started, totalFlag, "500"), wantErr: bothFlags},
		{name: "current that is not a number", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "many", totalFlag, "500"), wantErr: `invalid argument "many" for "--current"`},
		{name: "total that is not a number", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "1", totalFlag, "1.5"), wantErr: `invalid argument "1.5" for "--total"`},
		{name: "current over total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "501", totalFlag, "500"), wantErr: "current must not be greater than total"},
		{name: "zero total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "0", totalFlag, "0"), wantErr: "invalid progress"},
		{name: "negative current", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "-1", totalFlag, "500"), wantErr: "invalid progress"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &eventsControlPlane{err: tc.cpErr}
			var out bytes.Buffer
			setEventCmdGlobals(t, newEventsConn(t, fake), filepath.Join(t.TempDir(), "state.json"), &out)

			cmd := newAttestationEventCmd()
			cmd.SetArgs(tc.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				assert.Equal(t, tc.wantGraceful, errors.As(err, &GracefulError{}), "graceful error")
			} else {
				require.NoError(t, err)
			}

			got := fake.received()
			if !tc.wantSent {
				assert.Empty(t, got)
			} else {
				require.Len(t, got, 1)
				assert.Equal(t, runID, got[0].GetWorkflowRunId())
				assert.Equal(t, pb.WorkflowRunEvent_TYPE_CUSTOM, got[0].GetEvent().GetType())
				assert.Equal(t, sastScan, got[0].GetEvent().GetKey())
				assert.Nil(t, got[0].GetEvent().GetAttributes())
				if tc.wantProgress == nil {
					assert.Nil(t, got[0].GetEvent().GetProgress())
				} else {
					p := got[0].GetEvent().GetProgress()
					require.NotNil(t, p)
					assert.Equal(t, tc.wantProgress, []int64{p.GetCurrent(), p.GetTotal()})
				}
			}

			if tc.wantInfo != "" {
				assert.Contains(t, out.String(), tc.wantInfo)
			}
		})
	}
}

// setEventCmdGlobals points the globals that the command reads to the test, and restores them
func setEventCmdGlobals(t *testing.T, conn *grpc.ClientConn, statePath string, out io.Writer) {
	t.Helper()

	prevOpts, prevLogger, prevStatePath, prevID := ActionOpts, logger, attestationLocalStatePath, attestationID
	t.Cleanup(func() {
		ActionOpts, logger, attestationLocalStatePath, attestationID = prevOpts, prevLogger, prevStatePath, prevID
	})

	logger = zerolog.New(out)
	ActionOpts = &action.ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}
	attestationLocalStatePath = statePath
}

func newEventsConn(t *testing.T, fake *eventsControlPlane) *grpc.ClientConn {
	t.Helper()

	l := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	pb.RegisterAttestationServiceServer(srv, fake)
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
