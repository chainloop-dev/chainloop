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

package guac

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"cloud.google.com/go/storage"
	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	"github.com/chainloop-dev/chainloop/pkg/netguard"
	"github.com/fsouza/fake-gcs-server/fakestorage"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

func (s *testSuite) TestLoadBucket() {
	testCases := []struct {
		name   string
		bucket string
		errMsg string
	}{
		{"existing bucket", "existing-bucket", ""},
		{"non-existing bucket", "non-existing-bucket", "the bucket non-existing-bucket does not exist"},
		{"no bucket provided", "", "no bucket provided"},
	}

	for _, tc := range testCases {
		s.T().Run(tc.name, func(t *testing.T) {
			_, err := loadBucket(context.Background(), s.client, tc.bucket)
			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func (s *testSuite) TestUpload() {
	var content = []byte("test")
	const fileName = "sbom.json"
	metadata := &sdk.ChainloopMetadata{
		Workflow: &sdk.ChainloopMetadataWorkflow{
			ID:      "wid",
			Name:    "name",
			Project: "project",
		},
		WorkflowRun: &sdk.ChainloopMetadataWorkflowRun{
			ID: "wid",
		},
	}

	// Perform the upload
	bucket, err := loadBucket(context.Background(), s.client, s.bucket)
	require.NoError(s.T(), err)

	l := log.NewStdLogger(io.Discard)
	err = uploadToBucket(context.Background(), bucket, fileName, content, metadata, log.NewHelper(l))
	require.NoError(s.T(), err)

	// Check the uploaded file
	got := bucket.Object("sbom.json")
	attrs, err := got.Attrs(context.Background())
	require.NoError(s.T(), err)

	// Content
	assert.Equal(s.T(), int64(len(content)), attrs.Size)
	// Metadata
	assert.Equal(s.T(), map[string]string{
		"workflowID":      "wid",
		"workflowRunID":   "wid",
		"workflowName":    "name",
		"workflowProject": "project",
		"author":          "chainloop",
		"filename":        "sbom.json",
	}, attrs.Metadata)

	// Content type override
	assert.Equal(s.T(), "application/json", attrs.ContentType)
}

func (s *testSuite) TestUniqueFilename() {
	testCases := []struct {
		path     string
		filename string
		expected string
	}{
		{"", "sbom.json", "sbom-deadbeef.json"},
		{"", "attestation.json", "attestation-deadbeef.json"},
		{"", "sbom-cyclone-dx-123.xml", "sbom-cyclone-dx-123-deadbeef.xml"},
		{"path", "attestation.json", "path/attestation-deadbeef.json"},
	}

	for _, tc := range testCases {
		got := uniqueFilename(tc.path, tc.filename, "deadbeef")
		assert.Equal(s.T(), tc.expected, got)
	}
}

type testSuite struct {
	suite.Suite
	server *fakestorage.Server
	client *storage.Client
	bucket string
}

func (s *testSuite) SetupTest() {
	s.server = fakestorage.NewServer([]fakestorage.Object{
		{
			ObjectAttrs: fakestorage.ObjectAttrs{BucketName: "existing-bucket"},
		},
	})

	s.client = s.server.Client()
	s.bucket = "existing-bucket"
}

func (s *testSuite) TearDownTest() {
	s.server.Stop()
}

// TestRegisterRejectsNonServiceAccountCredentials proves the credential type is
// checked before the Google SDK is built: a non-service-account credential is
// refused by Register with no client created.
func (s *testSuite) TestRegisterRejectsNonServiceAccountCredentials() {
	integration, err := New(log.NewStdLogger(io.Discard))
	require.NoError(s.T(), err)

	payload, err := sdk.ToConfig(&registrationRequest{
		Bucket:      "some-bucket",
		Credentials: `{"type":"external_account"}`,
	})
	require.NoError(s.T(), err)

	_, err = integration.(*Integration).Register(context.Background(), &sdk.RegistrationRequest{Payload: payload})
	require.Error(s.T(), err)
	assert.ErrorContains(s.T(), err, "invalid credentials")
	assert.ErrorContains(s.T(), err, "service account key")
}

// Run all the tests
func TestGuacIntegration(t *testing.T) {
	suite.Run(t, new(testSuite))
}

func TestValidateGCSCredentials(t *testing.T) {
	const wantUnsupportedType = "unsupported Google credential type"
	const wantUnsupportedTokenURI = "unsupported token_uri"

	testCases := []struct {
		name    string
		creds   string
		wantErr string // substring to expect; empty means the credential is accepted
	}{
		{
			name:  "service account key is accepted",
			creds: `{"type":"service_account","project_id":"p"}`,
		},
		{
			name:  "service account key with the Google token endpoint is accepted",
			creds: `{"type":"service_account","token_uri":"https://oauth2.googleapis.com/token"}`,
		},
		{
			name:  "service account key with an older Google token endpoint is accepted",
			creds: `{"type":"service_account","token_uri":"https://accounts.google.com/o/oauth2/token"}`,
		},
		{
			name:    "other token endpoint is rejected",
			creds:   `{"type":"service_account","token_uri":"https://example.com/token"}`,
			wantErr: wantUnsupportedTokenURI,
		},
		{
			name:    "plain HTTP token endpoint is rejected",
			creds:   `{"type":"service_account","token_uri":"http://oauth2.googleapis.com/token"}`,
			wantErr: wantUnsupportedTokenURI,
		},
		{
			name:    "token endpoint is checked regardless of the key case",
			creds:   `{"type":"service_account","Token_URI":"https://example.com/token"}`,
			wantErr: wantUnsupportedTokenURI,
		},
		{
			name:    "external account is rejected",
			creds:   `{"type":"external_account"}`,
			wantErr: wantUnsupportedType,
		},
		{
			name:    "impersonated service account is rejected",
			creds:   `{"type":"impersonated_service_account"}`,
			wantErr: wantUnsupportedType,
		},
		{
			name:    "external account authorized user is rejected",
			creds:   `{"type":"external_account_authorized_user"}`,
			wantErr: wantUnsupportedType,
		},
		{
			name:    "authorized user is rejected",
			creds:   `{"type":"authorized_user"}`,
			wantErr: wantUnsupportedType,
		},
		{
			name:    "gdch service account is rejected",
			creds:   `{"type":"gdch_service_account"}`,
			wantErr: wantUnsupportedType,
		},
		{
			name:    "missing type is rejected",
			creds:   `{"project_id":"p"}`,
			wantErr: wantUnsupportedType,
		},
		{
			name:    "non-JSON is rejected",
			creds:   `-----BEGIN PRIVATE KEY-----`,
			wantErr: "credentials are not valid JSON",
		},
		{
			name:    "empty string is rejected",
			creds:   ``,
			wantErr: "credentials are not valid JSON",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGCSCredentials(tc.creds)
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// roundTripFunc answers the requests of a client in place of the network.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testServiceAccountKey(t *testing.T, tokenURI string) string {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)

	raw, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "sa@example.com", "token_uri": tokenURI,
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	require.NoError(t, err)

	return string(raw)
}

func TestNewStorageClient(t *testing.T) {
	t.Run("token and storage requests use the transport", func(t *testing.T) {
		var hosts []string
		transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Host)
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			if r.URL.Host == "oauth2.googleapis.com" {
				_, _ = rec.WriteString(`{"access_token":"test-token","token_type":"Bearer","expires_in":3600}`)
			} else {
				assert.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
				_, _ = rec.WriteString(`{"name":"my-bucket"}`)
			}
			return rec.Result(), nil
		})

		client, err := newStorageClient(t.Context(), testServiceAccountKey(t, "https://oauth2.googleapis.com/token"), transport)
		require.NoError(t, err)
		attrs, err := client.Bucket("my-bucket").Attrs(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "my-bucket", attrs.Name)
		assert.Equal(t, []string{"oauth2.googleapis.com", "storage.googleapis.com"}, hosts)
	})

	t.Run("destinations that are not public are refused", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			hits.Add(1)
		}))
		defer srv.Close()

		client, err := newStorageClient(t.Context(), testServiceAccountKey(t, srv.URL), netguard.Transport())
		require.NoError(t, err)
		_, err = client.Bucket("my-bucket").Attrs(t.Context())
		require.ErrorContains(t, err, netguard.ErrBlockedTarget.Error())
		assert.Zero(t, hits.Load())
	})
}
