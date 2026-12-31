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

package policies

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/pkg/errorsx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testProviderName = "test"
	testToken        = "test-token"
)

func TestResolveHTTPStatusHandling(t *testing.T) {
	testCases := []struct {
		name       string
		statusCode int
		body       string
		wantErr    error
		wantMsg    string // substring expected in error message
	}{
		{
			name:       "401 returns ErrUnauthorized with upstream message",
			statusCode: http.StatusUnauthorized,
			body:       "token expired",
			wantErr:    ErrUnauthorized,
			wantMsg:    "token expired",
		},
		{
			name:       "403 returns ErrUnauthorized with upstream message",
			statusCode: http.StatusForbidden,
			body:       "insufficient permissions",
			wantErr:    ErrUnauthorized,
			wantMsg:    "insufficient permissions",
		},
		{
			name:       "401 with JSON reason extracts reason field",
			statusCode: http.StatusUnauthorized,
			body:       `{"level":"info","code":"unauthenticated","reason":"repository has no linked projects"}`,
			wantErr:    ErrUnauthorized,
			wantMsg:    "repository has no linked projects",
		},
		{
			name:       "401 with empty body falls back to status text",
			statusCode: http.StatusUnauthorized,
			body:       "",
			wantErr:    ErrUnauthorized,
			wantMsg:    "401 Unauthorized",
		},
		{
			name:       "404 returns ErrNotFound",
			statusCode: http.StatusNotFound,
			wantErr:    ErrNotFound,
		},
		{
			name:       "500 returns generic error",
			statusCode: http.StatusInternalServerError,
			wantErr:    nil, // generic error, not a sentinel
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				if tc.body != "" {
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			defer server.Close()

			provider := &PolicyProvider{
				name: testProviderName,
				url:  server.URL,
			}

			_, _, err := provider.Resolve(t.Context(), "test-policy", "", ProviderAuthOpts{Token: testToken})
			require.Error(t, err)

			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
			} else {
				assert.NotErrorIs(t, err, ErrUnauthorized)
				assert.NotErrorIs(t, err, ErrNotFound)
				assert.Contains(t, err.Error(), fmt.Sprintf("got %d", tc.statusCode))

				var statusErr *UnexpectedStatusError
				require.ErrorAs(t, err, &statusErr)
				assert.Equal(t, tc.statusCode, statusErr.StatusCode)
			}
			if tc.wantMsg != "" {
				assert.Contains(t, err.Error(), tc.wantMsg)
			}
			if !errors.Is(tc.wantErr, ErrNotFound) {
				assert.True(t, errorsx.HasStack(err), "a provider failure must record a stack")
			}
		})
	}
}

func TestResolveTransportFailureRecordsStack(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	// Close the server so that the request fails in the transport.
	server.Close()

	provider := &PolicyProvider{name: testProviderName, url: server.URL}

	_, _, err := provider.Resolve(t.Context(), "test-policy", "", ProviderAuthOpts{Token: testToken})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error executing policy request")
	assert.True(t, errorsx.HasStack(err))
}

func TestResolveGroupHTTPStatusHandling(t *testing.T) {
	testCases := []struct {
		name       string
		statusCode int
		body       string
		wantErr    error
		wantMsg    string
	}{
		{
			name:       "401 returns ErrUnauthorized with upstream message",
			statusCode: http.StatusUnauthorized,
			body:       "invalid token",
			wantErr:    ErrUnauthorized,
			wantMsg:    "invalid token",
		},
		{
			name:       "403 returns ErrUnauthorized with upstream message",
			statusCode: http.StatusForbidden,
			body:       "access denied",
			wantErr:    ErrUnauthorized,
			wantMsg:    "access denied",
		},
		{
			name:       "404 returns ErrNotFound",
			statusCode: http.StatusNotFound,
			wantErr:    ErrNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				if tc.body != "" {
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			defer server.Close()

			provider := &PolicyProvider{
				name: testProviderName,
				url:  server.URL,
			}

			_, _, err := provider.ResolveGroup(t.Context(), "test-group", "", ProviderAuthOpts{Token: testToken})
			require.Error(t, err)
			assert.ErrorIs(t, err, tc.wantErr)
			if tc.wantMsg != "" {
				assert.Contains(t, err.Error(), tc.wantMsg)
			}
		})
	}
}

func TestProviderForwardsCLIVersionHeader(t *testing.T) {
	testCases := []struct {
		name       string
		cliVersion string
		wantHeader string
	}{
		{
			name:       "header forwarded when set",
			cliVersion: "v1.94.2-oss",
			wantHeader: "v1.94.2-oss",
		},
		{
			name:       "header omitted when empty",
			cliVersion: "",
			wantHeader: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				resolveHeader, groupHeader, validateHeader string
			)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got := r.Header.Get("Chainloop-Cli-Version")
				switch {
				case strings.Contains(r.URL.Path, "/policies/validate"):
					validateHeader = got
				case strings.Contains(r.URL.Path, "/groups/"):
					groupHeader = got
				default:
					resolveHeader = got
				}
				// minimal valid response
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer server.Close()

			provider := &PolicyProvider{name: testProviderName, url: server.URL}
			authOpts := ProviderAuthOpts{Token: testToken, CLIVersion: tc.cliVersion}

			_, _, _ = provider.Resolve(t.Context(), "p1", "", authOpts)
			_, _, _ = provider.ResolveGroup(t.Context(), "g1", "", authOpts)
			_ = provider.ValidateAttachment(t.Context(), &schemaapi.PolicyAttachment{}, authOpts)

			assert.Equal(t, tc.wantHeader, resolveHeader, "Resolve")
			assert.Equal(t, tc.wantHeader, groupHeader, "ResolveGroup")
			assert.Equal(t, tc.wantHeader, validateHeader, "ValidateAttachment")
		})
	}
}

func TestResolveForwardsIgnoreCLICompatibility(t *testing.T) {
	testCases := []struct {
		name      string
		opts      []ResolveOption
		wantParam string
	}{
		{
			name:      "include_all_versions set when ignoring CLI compatibility",
			opts:      []ResolveOption{WithIgnoreCLICompatibility()},
			wantParam: "true",
		},
		{
			name:      "param omitted when no options passed",
			opts:      nil,
			wantParam: "",
		},
		{
			name:      "nil option is ignored without panicking",
			opts:      []ResolveOption{nil},
			wantParam: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var policyParam, groupParam string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got := r.URL.Query().Get("include_all_versions")
				if strings.Contains(r.URL.Path, "/groups/") {
					groupParam = got
				} else {
					policyParam = got
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer server.Close()

			provider := &PolicyProvider{name: testProviderName, url: server.URL}
			authOpts := ProviderAuthOpts{Token: testToken}

			_, _, err := provider.Resolve(t.Context(), "p1", "", authOpts, tc.opts...)
			require.NoError(t, err)
			_, _, err = provider.ResolveGroup(t.Context(), "g1", "", authOpts, tc.opts...)
			require.NoError(t, err)

			assert.Equal(t, tc.wantParam, policyParam, "Resolve")
			assert.Equal(t, tc.wantParam, groupParam, "ResolveGroup")
		})
	}
}

func TestValidateAttachmentHTTPStatusHandling(t *testing.T) {
	testCases := []struct {
		name       string
		statusCode int
		body       string
		wantErr    error
		wantMsg    string
		errNil     bool
	}{
		{
			name:       "401 returns ErrUnauthorized with upstream message",
			statusCode: http.StatusUnauthorized,
			body:       "token revoked",
			wantErr:    ErrUnauthorized,
			wantMsg:    "token revoked",
		},
		{
			name:       "403 returns ErrUnauthorized with upstream message",
			statusCode: http.StatusForbidden,
			body:       "org mismatch",
			wantErr:    ErrUnauthorized,
			wantMsg:    "org mismatch",
		},
		{
			name:       "404 is ignored",
			statusCode: http.StatusNotFound,
			errNil:     true,
		},
		{
			name:       "405 is ignored",
			statusCode: http.StatusMethodNotAllowed,
			errNil:     true,
		},
		{
			name:       "500 returns generic error",
			statusCode: http.StatusInternalServerError,
			wantErr:    nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				if tc.body != "" {
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			defer server.Close()

			provider := &PolicyProvider{
				name: testProviderName,
				url:  server.URL,
			}

			err := provider.ValidateAttachment(t.Context(), nil, ProviderAuthOpts{Token: testToken})
			if tc.errNil {
				assert.NoError(t, err)
				return
			}

			require.Error(t, err)
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
			} else {
				assert.NotErrorIs(t, err, ErrUnauthorized)
				assert.Contains(t, err.Error(), fmt.Sprintf("got %d", tc.statusCode))
			}
			if tc.wantMsg != "" {
				assert.Contains(t, err.Error(), tc.wantMsg)
			}
		})
	}
}
