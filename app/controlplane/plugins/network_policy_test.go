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

package plugins

import (
	"encoding/json"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	smtpID          = "smtp"
	dependencyTrack = "dependency-track"
)

// TestLoadNetworkPolicy checks that the network policy reaches the plugins in
// both of their forms: built-in, and as the separate programs of the release
// image, which take precedence.
func TestLoadNetworkPolicy(t *testing.T) {
	binDir := t.TempDir()
	for _, name := range []string{smtpID, dependencyTrack} {
		// #nosec G204 - the arguments are the constants above
		out, err := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", filepath.Join(binDir, "chainloop-plugin-"+name), "./core/"+name+"/v1/cmd").CombinedOutput()
		require.NoError(t, err, string(out))
	}

	for _, form := range []struct{ name, dir string }{{"built-in", ""}, {"separate program", binDir}} {
		for _, block := range []bool{false, true} {
			t.Run(form.name+map[bool]string{false: " allowed", true: " blocked"}[block], func(t *testing.T) {
				available, err := Load(form.dir, sdk.NetworkPolicy{BlockPrivateTargets: block}, log.NewStdLogger(io.Discard))
				require.NoError(t, err)
				defer available.Cleanup()

				for _, id := range []string{smtpID, dependencyTrack} {
					addr, conns := listen(t)
					host, port, err := net.SplitHostPort(addr)
					require.NoError(t, err)

					payload, err := json.Marshal(map[string]map[string]any{
						smtpID:          {"to": "to@example.com", "from": "from@example.com", "user": "u", "password": "p", "host": host, "port": port},
						dependencyTrack: {"instanceURI": "http://" + addr, "apiKey": "k"},
					}[id])
					require.NoError(t, err)

					p, err := available.FindByID(id)
					require.NoError(t, err)
					_, err = p.Register(t.Context(), &sdk.RegistrationRequest{Payload: payload})
					require.Error(t, err)

					if block {
						assert.ErrorContains(t, err, sdk.ErrBlockedTarget.Error(), id)
						assert.Zero(t, conns.Load(), id)
					} else {
						assert.Positive(t, conns.Load(), id)
					}
				}
			})
		}
	}
}

// listen counts the connections it gets on the loopback interface and closes them.
func listen(t *testing.T) (string, *atomic.Int32) {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })

	var conns atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			_ = c.Close()
		}
	}()

	return l.Addr().String(), &conns
}
