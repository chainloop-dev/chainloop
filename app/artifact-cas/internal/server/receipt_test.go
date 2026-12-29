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

package server

import (
	"bytes"
	"net/url"
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/app/artifact-cas/internal/service"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/cache"
	"github.com/chainloop-dev/chainloop/pkg/cache/casexistence"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/grpcconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A file stored before receipts existed has none. The next upload by a project, with the client
// that the CLI uses, must create its receipt, or the push of the attestation fails.
func TestReceiptForAFileStoredBeforeReceipts(t *testing.T) {
	const projectA, projectB = "project-a", "project-b"
	// More than one chunk of the client
	content := bytes.Repeat([]byte("chainloop"), 512<<10)
	digest, err := casclient.Digest(bytes.NewReader(content))
	require.NoError(t, err)

	existence, err := cache.New[casexistence.Entry](cache.WithTTL(time.Hour))
	require.NoError(t, err)
	opts := casTestOpts(t)
	svcOpts := []service.NewOpt{service.WithStagingDir(t.TempDir()), service.WithExistenceCache(existence)}
	opts.ByteService = service.NewByteStreamService(opts.Providers, svcOpts...)
	opts.ResourceSvc = service.NewResourceService(opts.Providers, svcOpts...)
	sharedURL, _ := startCASTestServers(t, opts)
	endpoint, err := url.Parse(sharedURL)
	require.NoError(t, err)

	client := func(role casJWT.Role, tokenOpts ...casJWT.GenerateOpt) *casclient.Client {
		conn, err := grpcconn.New(endpoint.Host, casTestToken(t, role, 0, time.Minute, tokenOpts...), grpcconn.WithInsecure(true))
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		return casclient.New(conn)
	}
	upload := func(tokenOpts ...casJWT.GenerateOpt) {
		_, err := client(casJWT.Uploader, tokenOpts...).Upload(t.Context(), bytes.NewReader(content), casTestFileName, digest)
		require.NoError(t, err)
	}
	hasReceipt := func(project string) bool {
		info, err := client(casJWT.Downloader, casJWT.WithProjectID(project)).Describe(t.Context(), digest)
		require.NoError(t, err)
		assert.Equal(t, int64(len(content)), info.Size)
		return info.HasReceipt
	}

	// The token of an earlier control plane has no project. The second upload uses the existence cache.
	upload()
	upload()
	assert.False(t, hasReceipt(projectA))

	upload(casJWT.WithProjectID(projectA))
	assert.True(t, hasReceipt(projectA))
	assert.False(t, hasReceipt(projectB))

	upload(casJWT.WithProjectID(projectB))
	assert.True(t, hasReceipt(projectB))
}
