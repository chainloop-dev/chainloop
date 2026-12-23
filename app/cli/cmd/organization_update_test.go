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
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/rs/zerolog"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

const oldOrganizationName = "old"

// renameArgs renames the organization "old" to "new", with extra flags
func renameArgs(extra ...string) []string {
	return append([]string{"--name", oldOrganizationName, "--new-name", "new"}, extra...)
}

func TestOrganizationUpdateRejectsCombinedRename(t *testing.T) {
	cmd := newOrganizationUpdateCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(renameArgs("--block=false"))

	require.ErrorContains(t, cmd.Execute(), "none of the others can be")
}

func TestOrganizationUpdateCanDeclineRename(t *testing.T) {
	input, err := os.Open(os.DevNull)
	require.NoError(t, err)
	previousInput, previousYes := os.Stdin, flagYes
	t.Cleanup(func() {
		os.Stdin, flagYes = previousInput, previousYes
		require.NoError(t, input.Close())
	})
	os.Stdin, flagYes = input, false

	cmd := newOrganizationUpdateCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(renameArgs())

	var execErr error
	prompt := captureStdout(t, func() { execErr = cmd.Execute() })
	require.ErrorContains(t, execErr, "organization rename canceled")

	// The prompt names both names, and warns about API tokens and the freed old name (R-004)
	assert.Contains(t, prompt, `"old" to "new"`)
	assert.Contains(t, prompt, "may need new API tokens")
	assert.Contains(t, prompt, "another organization can take the old name")
}

// With --yes the CLI renames with no prompt, repeats the warning, and updates the saved organization
func TestOrganizationUpdateRenamesWithYes(t *testing.T) {
	fake := &orgControlPlane{}
	conn := newOrgConn(t, fake)

	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(path, []byte("organization = 'old'\n"), 0o600))

	var out bytes.Buffer
	// The command runs the config initializer, so flagCfgFile keeps it on the test file
	prevOpts, prevLogger, prevYes, prevCfgFile, prevConfig := ActionOpts, logger, flagYes, flagCfgFile, viper.ConfigFileUsed()
	t.Cleanup(func() {
		ActionOpts, logger, flagYes, flagCfgFile = prevOpts, prevLogger, prevYes, prevCfgFile
		viper.SetConfigFile(prevConfig)
	})
	ActionOpts = &action.ActionsOpts{CPConnection: conn, Logger: zerolog.Nop()}
	logger = zerolog.New(&out)
	flagYes = true
	flagCfgFile = path

	cmd := newOrganizationUpdateCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(renameArgs())

	var err error
	stdout := captureStdout(t, func() { err = cmd.Execute() })
	require.NoError(t, err)

	assert.NotContains(t, stdout, "Please confirm")
	assert.Equal(t, "new", fake.lastNewName())
	assert.Contains(t, out.String(), `References to \"old\" keep the old name, and another organization can now take it`)
	assert.Contains(t, out.String(), "may need new API tokens")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "organization = 'new'")
}

// captureStdout returns what fn prints to os.Stdout
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	require.NoError(t, err)
	prev := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = prev }()

	fn()
	require.NoError(t, w.Close())
	data, err := io.ReadAll(r)
	require.NoError(t, err)

	return string(data)
}

// orgControlPlane renames the organization to the new name of the request
type orgControlPlane struct {
	pb.UnimplementedOrganizationServiceServer
	mu      sync.Mutex
	newName string
}

func (f *orgControlPlane) Update(_ context.Context, req *pb.OrganizationServiceUpdateRequest) (*pb.OrganizationServiceUpdateResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newName = req.GetNewName()

	return &pb.OrganizationServiceUpdateResponse{Result: &pb.OrgItem{Name: req.GetNewName()}}, nil
}

func (f *orgControlPlane) lastNewName() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.newName
}

func newOrgConn(t *testing.T, fake *orgControlPlane) *grpc.ClientConn {
	t.Helper()

	l := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	pb.RegisterOrganizationServiceServer(srv, fake)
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

func TestRenameSavedOrganizationIgnoresOverrides(t *testing.T) {
	t.Setenv("CHAINLOOP_ORGANIZATION", oldOrganizationName)
	t.Setenv("CHAINLOOP_INSECURE", "true")

	for _, saved := range []string{oldOrganizationName, "unrelated"} {
		t.Run(saved, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			contents := "organization = '" + saved + "'\ninsecure = false\n"
			require.NoError(t, os.WriteFile(path, []byte(contents), 0o600))
			require.NoError(t, renameSavedOrganization(path, oldOrganizationName, "new"))

			data, err := os.ReadFile(path)
			require.NoError(t, err)
			if saved == "unrelated" {
				require.Equal(t, contents, string(data))
				return
			}
			require.Contains(t, string(data), "organization = 'new'")
			require.Contains(t, string(data), "insecure = false")
		})
	}
}
