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

package smtp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	"github.com/chainloop-dev/chainloop/pkg/netguard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateRegistrationInput(t *testing.T) {
	testCases := []struct {
		name   string
		input  map[string]interface{}
		errMsg string
	}{
		{
			name:   "missing properties",
			input:  map[string]interface{}{},
			errMsg: "missing properties: 'to', 'from', 'user'",
		},
		{
			name:  "valid request",
			input: map[string]interface{}{"from": "test@example.com", "to": "test@example.com", "host": "smtp.service.example.com", "port": "25", "user": "test", "password": "test"},
		},
		{
			name:   "invalid email",
			input:  map[string]interface{}{"from": "testexample.com", "to": "test@example.com", "host": "smtp.service.example.com", "port": "25", "user": "test", "password": "test"},
			errMsg: "is not valid 'email'",
		},
	}

	integration, err := New(nil, sdk.NetworkPolicy{})
	require.NoError(t, err)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := json.Marshal(tc.input)
			require.NoError(t, err)
			err = sdk.ValidateRegistrationRequest(integration, payload)
			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateAttachmentInput(t *testing.T) {
	testCases := []struct {
		name   string
		input  map[string]interface{}
		errMsg string
	}{
		{
			name:  "valid with no optional cc",
			input: map[string]interface{}{},
		},
		{
			name:  "valid cc format",
			input: map[string]interface{}{"cc": "test@example.com"},
		},
		{
			name:   "invalid cc format",
			input:  map[string]interface{}{"cc": "testexample.com"},
			errMsg: "is not valid 'email'",
		},
	}

	integration, err := New(nil, sdk.NetworkPolicy{})
	require.NoError(t, err)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := json.Marshal(tc.input)
			require.NoError(t, err)
			err = sdk.ValidateAttachmentRequest(integration, payload)
			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestNewIntegration(t *testing.T) {
	_, err := New(nil, sdk.NetworkPolicy{})
	assert.NoError(t, err)
}

func TestRegisterNetworkPolicy(t *testing.T) {
	testCases := []struct {
		name      string
		netPolicy sdk.NetworkPolicy
		blocked   bool
	}{
		{name: "private targets allowed by default"},
		{name: "private targets blocked", netPolicy: sdk.NetworkPolicy{BlockPrivateTargets: true}, blocked: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			addr, received := fakeSMTPServer(t)
			host, port, err := net.SplitHostPort(addr)
			require.NoError(t, err)

			integration, err := New(nil, tc.netPolicy)
			require.NoError(t, err)

			payload, err := json.Marshal(map[string]string{
				"to": "to@example.com", "from": "from@example.com", "user": "user", "password": "pass", "host": host, "port": port,
			})
			require.NoError(t, err)

			_, err = integration.Register(context.Background(), &sdk.RegistrationRequest{Payload: payload})
			if tc.blocked {
				require.ErrorIs(t, err, netguard.ErrBlockedTarget)
				assert.Empty(t, received)
				return
			}

			require.NoError(t, err)
			assert.Contains(t, <-received, "New SMTP integration added")
		})
	}
}

// fakeSMTPServer accepts one SMTP session on the loopback interface and sends
// the message it gets to the returned channel.
func fakeSMTPServer(t *testing.T) (string, <-chan string) {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })

	received := make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		r := bufio.NewReader(conn)
		fmt.Fprint(conn, "220 test ESMTP\r\n")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}

			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"):
				fmt.Fprint(conn, "250-test\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(cmd, "AUTH"):
				fmt.Fprint(conn, "235 ok\r\n")
			case cmd == "DATA":
				fmt.Fprint(conn, "354 go ahead\r\n")
				var msg strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					msg.WriteString(l)
				}
				received <- msg.String()
				fmt.Fprint(conn, "250 ok\r\n")
			case cmd == "QUIT":
				fmt.Fprint(conn, "221 bye\r\n")
				return
			default:
				fmt.Fprint(conn, "250 ok\r\n")
			}
		}
	}()

	return l.Addr().String(), received
}
