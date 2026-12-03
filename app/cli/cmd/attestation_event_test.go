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
	"io"
	"net"
	"path/filepath"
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

// The failures of chainloop attestation event are warnings, and the command exits with success.
// The command has no --name flag, so a call with it fails as an unknown flag (spec issue-3878 R-003).
func TestAttestationEventCmd(t *testing.T) {
	const (
		runID         = "4f8d2b7e-8c1b-4b1e-9f3a-2a6f1b2c3d4e"
		invalidStatus = "invalid status"
		stepFlag      = "--step"
		statusFlag    = "--status"
		started       = "started"
		sastScan      = "sast-scan"
		currentFlag   = "--current"
		totalFlag     = "--total"
		bothFlags     = "set both --current and --total, or neither"
	)
	// remote selects remote state, so no local state is needed
	remote := func(args ...string) []string { return append(args, "--attestation-id", runID) }

	testCases := []struct {
		name     string
		args     []string
		cpErr    error
		wantSent bool
		wantKey  string
		// wantProgress is the current and total of the sent event, nil for no progress
		wantProgress []int64
		wantWarn     string
		wantInfo     string
		wantErr      string
	}{
		{
			name: "recorded", args: remote(stepFlag, sastScan, statusFlag, started, "--message", "Semgrep"),
			wantSent: true, wantKey: sastScan, wantInfo: "event recorded",
		},
		{
			name: "rejected by the control plane", args: remote(stepFlag, "sast.scan", statusFlag, started),
			cpErr: status.Error(codes.InvalidArgument, "custom event key"), wantSent: true, wantKey: "sast.scan", wantWarn: "custom event key",
		},
		{
			name: "control plane without custom events", args: remote(stepFlag, sastScan, statusFlag, started),
			cpErr: status.Error(codes.Unimplemented, "unknown method"), wantSent: true, wantKey: sastScan, wantWarn: "unknown method",
		},
		{name: "no attestation in progress", args: []string{stepFlag, sastScan, statusFlag, started}, wantWarn: "not yet initialized"},
		{name: "invalid status", args: remote(stepFlag, sastScan, statusFlag, "done"), wantWarn: invalidStatus},
		{name: "missing status", args: remote(stepFlag, sastScan), wantWarn: invalidStatus},
		{name: "missing step", args: remote(statusFlag, started), wantWarn: "--step is required"},
		{name: "the removed --name flag", args: remote("--name", sastScan, statusFlag, started), wantErr: "unknown flag: --name"},
		{name: "positional argument", args: remote(sastScan, statusFlag, started), wantWarn: "unexpected arguments"},
		{
			name: "progress", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "240", totalFlag, "500"),
			wantSent: true, wantKey: sastScan, wantProgress: []int64{240, 500}, wantInfo: "event recorded",
		},
		{
			name: "progress at zero", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "0", totalFlag, "500"),
			wantSent: true, wantKey: sastScan, wantProgress: []int64{0, 500}, wantInfo: "event recorded",
		},
		{name: "empty current and total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag+"=", totalFlag+"="), wantWarn: "invalid --current"},
		{name: "current with no total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "240"), wantWarn: bothFlags},
		{name: "total with no current", args: remote(stepFlag, sastScan, statusFlag, started, totalFlag, "500"), wantWarn: bothFlags},
		{name: "current that is not a number", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "many", totalFlag, "500"), wantWarn: "invalid --current"},
		{name: "total that is not a number", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "1", totalFlag, "1.5"), wantWarn: "invalid --total"},
		{name: "current over total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "501", totalFlag, "500"), wantWarn: "current must not be greater than total"},
		{name: "zero total", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "0", totalFlag, "0"), wantWarn: "invalid progress"},
		{name: "negative current", args: remote(stepFlag, sastScan, statusFlag, started, currentFlag, "-1", totalFlag, "500"), wantWarn: "invalid progress"},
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
				assert.Equal(t, tc.wantKey, got[0].GetEvent().GetKey())
				assert.Nil(t, got[0].GetEvent().GetAttributes())
				if tc.wantProgress == nil {
					assert.Nil(t, got[0].GetEvent().GetProgress())
				} else {
					p := got[0].GetEvent().GetProgress()
					require.NotNil(t, p)
					assert.Equal(t, tc.wantProgress, []int64{p.GetCurrent(), p.GetTotal()})
				}
			}

			if tc.wantWarn != "" {
				assert.Contains(t, out.String(), `"level":"warn"`)
				assert.Contains(t, out.String(), tc.wantWarn)
			}
			if tc.wantInfo != "" {
				assert.NotContains(t, out.String(), `"level":"warn"`)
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
