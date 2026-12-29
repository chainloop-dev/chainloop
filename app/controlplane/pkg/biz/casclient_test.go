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

package biz_test

import (
	"context"
	"fmt"
	"testing"

	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/casclient/mocks"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestIsReady(t *testing.T) {
	validConf := &conf.Bootstrap_CASServer{
		Grpc: &conf.Server_GRPC{Addr: "localhost:1111"},
	}

	testCases := []struct {
		name     string
		config   *conf.Bootstrap_CASServer
		casReady bool
		want     bool
		wantErr  bool
	}{
		{
			name:    "missing configuration",
			config:  &conf.Bootstrap_CASServer{},
			wantErr: true,
		},
		{
			name:    "invalid configuration",
			config:  &conf.Bootstrap_CASServer{Grpc: &conf.Server_GRPC{}},
			wantErr: true,
		},
		{
			name:    "not ready configuration",
			config:  validConf,
			wantErr: false,
		},
		{
			name:     "ready configuration",
			config:   validConf,
			casReady: true,
			want:     true,
			wantErr:  false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(_ *testing.T) {
			clientProvider := func(_ *conf.Bootstrap_CASServer, _ string) (casclient.DownloaderUploader, func(), error) {
				c := mocks.NewDownloaderUploader(t)
				c.On("IsReady", mock.Anything).Return(tc.casReady, nil)
				return c, func() {}, nil
			}
			uc := biz.NewCASClientUseCase(nil, tc.config, nil, biz.WithClientFactory(clientProvider))

			got, err := uc.IsReady(context.Background())
			if tc.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestHasUploadReceipt(t *testing.T) {
	const digest = "sha256:b5bb9d8014a0f9b1d61e21e796d78dccdf1352f23cd32812f4850b878ae4944c"
	projectID := uuid.New()

	testCases := []struct {
		name      string
		projectID uuid.UUID
		info      *casclient.ResourceInfo
		err       error
		want      bool
		wantErr   bool
	}{
		{name: "receipt", projectID: projectID, info: &casclient.ResourceInfo{HasReceipt: true}, want: true},
		{name: "no receipt", projectID: projectID, info: &casclient.ResourceInfo{}},
		{name: "artifact not in the storage", projectID: projectID, err: fmt.Errorf("describe: %w", status.Error(codes.NotFound, "not found"))},
		{name: "storage error", projectID: projectID, err: status.Error(codes.Internal, "server error"), wantErr: true},
		{name: "no project", wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			factory := func(_ *conf.Bootstrap_CASServer, token string) (casclient.DownloaderUploader, func(), error) {
				claims := &casJWT.Claims{}
				_, _, err := jwt.NewParser().ParseUnverified(token, claims)
				require.NoError(t, err)
				assert.Equal(t, tc.projectID.String(), claims.ProjectID)
				assert.Equal(t, digest, claims.Digest)
				assert.Equal(t, casJWT.Downloader, claims.Role)

				c := mocks.NewDownloaderUploader(t)
				c.On("Describe", mock.Anything, digest).Return(tc.info, tc.err)
				return c, func() {}, nil
			}
			credsUC, err := biz.NewCASCredentialsUseCase(&conf.Auth{CasRobotAccountPrivateKeyPath: "testdata/test-key.ec.pem"})
			require.NoError(t, err)
			uc := biz.NewCASClientUseCase(credsUC, &conf.Bootstrap_CASServer{Grpc: &conf.Server_GRPC{Addr: "localhost:1111"}}, nil, biz.WithClientFactory(factory))

			got, err := uc.HasUploadReceipt(context.Background(), "OCI", "secret", uuid.New(), tc.projectID, digest)
			assert.Equal(t, tc.wantErr, err != nil, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
