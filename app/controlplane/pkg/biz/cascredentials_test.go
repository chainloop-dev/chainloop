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

package biz_test

import (
	"testing"

	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateTemporaryCredentialsDigest(t *testing.T) {
	const digest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	testCases := []struct {
		name    string
		role    casJWT.Role
		digest  string
		wantErr bool
	}{
		{name: "downloader with digest", role: casJWT.Downloader, digest: digest},
		{name: "downloader without digest", role: casJWT.Downloader, wantErr: true},
		{name: "downloader with invalid digest", role: casJWT.Downloader, digest: "sha256:nothex", wantErr: true},
		{name: "uploader with digest", role: casJWT.Uploader, digest: digest},
		{name: "uploader without digest", role: casJWT.Uploader},
	}

	uc, err := biz.NewCASCredentialsUseCase(&conf.Auth{CasRobotAccountPrivateKeyPath: "testdata/test-key.ec.pem"})
	require.NoError(t, err)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			token, err := uc.GenerateTemporaryCredentials(&biz.CASCredsOpts{
				BackendType: "test-backend",
				SecretPath:  "secret",
				Role:        tc.role,
				OrgID:       uuid.New(),
				Digest:      tc.digest,
			})
			if tc.wantErr {
				assert.True(t, biz.IsErrValidation(err), "expected validation error, got %v", err)
				assert.Empty(t, token)
				return
			}
			require.NoError(t, err)
			assert.NotEmpty(t, token)
		})
	}
}
