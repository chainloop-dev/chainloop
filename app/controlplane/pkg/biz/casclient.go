//
// Copyright 2024-2026 The Chainloop Authors.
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

package biz

import (
	"context"
	"errors"
	"fmt"
	"io"

	"buf.build/go/protovalidate"

	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/grpcconn"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/chainloop-dev/chainloop/pkg/servicelogger"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var casClientTracer = otelx.Tracer("chainloop-controlplane", "biz/casclient")

type CASClientUseCase struct {
	// to generate temporary credentials
	credsProvider *CASCredentialsUseCase
	// configuration to generate the client
	casServerConf *conf.Bootstrap_CASServer
	// factory to generate the client
	casClientFactory CASClientFactory
	logger           *log.Helper
}

type CASUploader interface {
	Upload(ctx context.Context, backendType, secretID string, orgID uuid.UUID, content io.Reader, filename, digest string) error
}

type CASDownloader interface {
	Download(ctx context.Context, backendType, secretID string, orgID uuid.UUID, w io.Writer, digest string) error
}

type CASReceiptChecker interface {
	// HasUploadReceipt reports if the project uploaded the full content of the artifact.
	// It is false when the artifact is not in the storage.
	HasUploadReceipt(ctx context.Context, backendType, secretID string, orgID, projectID uuid.UUID, digest string) (bool, error)
}

type CASClient interface {
	CASUploader
	CASDownloader
	CASReceiptChecker
}

// Function that returns a CAS client including a connection closer method
type CASClientFactory func(conf *conf.Bootstrap_CASServer, token string) (casclient.DownloaderUploader, func(), error)
type CASClientOpts func(u *CASClientUseCase)

func WithClientFactory(f CASClientFactory) CASClientOpts {
	return func(c *CASClientUseCase) {
		c.casClientFactory = f
	}
}

func NewCASClientUseCase(credsProvider *CASCredentialsUseCase, config *conf.Bootstrap_CASServer, l log.Logger, opts ...CASClientOpts) *CASClientUseCase {
	helper := servicelogger.ScopedHelper(l, "biz/cas-client")

	// generate a client from the given configuration
	defaultCasClientFactory := func(conf *conf.Bootstrap_CASServer, token string) (casclient.DownloaderUploader, func(), error) {
		conn, err := grpcconn.New(conf.GetGrpc().GetAddr(), token, grpcconn.WithInsecure(conf.GetInsecure()))
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create grpc connection: %w", err)
		}

		closerFn := func() {
			err := conn.Close()
			if err != nil {
				helper.Error(err)
			}
		}

		return casclient.New(conn), closerFn, err
	}

	uc := &CASClientUseCase{
		credsProvider:    credsProvider,
		casServerConf:    config,
		logger:           helper,
		casClientFactory: defaultCasClientFactory,
	}

	for _, opt := range opts {
		opt(uc)
	}

	return uc
}

// The secretID is embedded in the JWT token and is used to identify the secret by the CAS server
func (uc *CASClientUseCase) Upload(ctx context.Context, backendType, secretID string, orgID uuid.UUID, content io.Reader, filename, digest string) error {
	ctx, span := otelx.Start(ctx, casClientTracer, "CASClientUseCase.Upload")
	defer span.End()

	uc.logger.Infow("msg", "upload initialized", "filename", filename, "digest", digest)

	// client with temporary set of credentials
	// SourceInternal flags this as the control plane's own traffic so the CAS doesn't emit audit events for it
	client, closeFn, err := uc.casAPIClient(&CASCredsOpts{BackendType: backendType, SecretPath: secretID, Role: casJWT.Uploader, OrgID: orgID, SourceInternal: true, Digest: digest})
	if err != nil {
		return fmt.Errorf("failed to create cas client: %w", err)
	}
	defer closeFn()

	status, err := client.Upload(ctx, content, filename, digest)
	if err != nil {
		return fmt.Errorf("failed to upload content: %w", err)
	}

	uc.logger.Infow("msg", "upload finished", "status", status)

	return nil
}

func (uc *CASClientUseCase) Download(ctx context.Context, backendType, secretID string, orgID uuid.UUID, w io.Writer, digest string) error {
	ctx, span := otelx.Start(ctx, casClientTracer, "CASClientUseCase.Download")
	defer span.End()

	uc.logger.Infow("msg", "download initialized", "digest", digest)

	// SourceInternal flags this as the control plane's own traffic so the CAS doesn't emit audit events for it
	client, closeFn, err := uc.casAPIClient(&CASCredsOpts{BackendType: backendType, SecretPath: secretID, Role: casJWT.Downloader, OrgID: orgID, SourceInternal: true, Digest: digest})
	if err != nil {
		return fmt.Errorf("failed to create cas client: %w", err)
	}
	defer closeFn()

	if err := client.Download(ctx, w, digest); err != nil {
		return fmt.Errorf("failed to download content: %w", err)
	}

	uc.logger.Infow("msg", "download finalized", "digest", digest)

	return nil
}

func (uc *CASClientUseCase) HasUploadReceipt(ctx context.Context, backendType, secretID string, orgID, projectID uuid.UUID, digest string) (bool, error) {
	ctx, span := otelx.Start(ctx, casClientTracer, "CASClientUseCase.HasUploadReceipt")
	defer span.End()

	if projectID == uuid.Nil {
		return false, errors.New("project id is required")
	}

	client, closeFn, err := uc.casAPIClient(&CASCredsOpts{BackendType: backendType, SecretPath: secretID, Role: casJWT.Downloader, OrgID: orgID, Digest: digest, ProjectID: projectID})
	if err != nil {
		return false, fmt.Errorf("failed to create cas client: %w", err)
	}
	defer closeFn()

	info, err := client.Describe(ctx, digest)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return false, nil
		}

		return false, fmt.Errorf("failed to look up the upload receipt: %w", err)
	}

	return info.HasReceipt, nil
}

// create a client with a temporary set of credentials for a specific operation
func (uc *CASClientUseCase) casAPIClient(backendRef *CASCredsOpts) (casclient.DownloaderUploader, func(), error) {
	token, err := uc.credsProvider.GenerateTemporaryCredentials(backendRef)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to generate temporary credentials: %w", err)
	}

	// Initialize connection to CAS server
	return uc.casClientFactory(uc.casServerConf, token)
}

// If the CAS server can be reached and reports readiness
func (uc *CASClientUseCase) IsReady(ctx context.Context) (bool, error) {
	ctx, span := otelx.Start(ctx, casClientTracer, "CASClientUseCase.IsReady")
	defer span.End()

	if uc.casServerConf == nil {
		return false, errors.New("missing CAS server configuration")
	}

	if err := protovalidate.Validate(uc.casServerConf); err != nil {
		return false, fmt.Errorf("invalid CAS client configuration: %w", err)
	}

	c, closeFn, err := uc.casClientFactory(uc.casServerConf, "")
	if err != nil {
		return false, fmt.Errorf("failed to create CAS client: %w", err)
	}
	defer closeFn()

	return c.IsReady(ctx)
}
