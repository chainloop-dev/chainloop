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

package service

import (
	"context"
	"errors"
	"fmt"
	"syscall"

	backend "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	"github.com/chainloop-dev/chainloop/pkg/cache"
	"github.com/chainloop-dev/chainloop/pkg/cache/casexistence"
	"github.com/chainloop-dev/chainloop/pkg/servicelogger"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/wire"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ProviderSet is service providers.
var ProviderSet = wire.NewSet(NewByteStreamService, NewResourceService, NewDownloadService)

type commonService struct {
	log      *log.Helper
	backends backend.Providers
	// best-effort audit events publisher, nil-safe
	audit *AuditDispatcher
	// stagingDir is the local directory where uploads and downloads are staged
	// on disk while their SHA256 is verified: uploads before reaching the
	// backend, downloads before the first byte is sent to the client. It must be
	// set and writable: leaving it empty is a deployment error and transfers are
	// refused rather than staged somewhere unintended.
	stagingDir string
	// existence caches the blobs known to exist in a backend, nil when disabled
	existence cache.Cache[casexistence.Entry]
	// clients caches the backend clients loaded for uploads, nil when disabled
	clients *expirable.LRU[string, backend.UploaderDownloader]
	// paceHook, when set, is called once per transferred chunk (uploads and
	// downloads) with the bytes transferred so far. Production wiring never
	// sets it; transfer-pace tests use it to stall the consumer mid-stream and
	// observe the end-to-end HTTP/2 backpressure through the shared endpoint.
	paceHook func(transferred int64)
}

func (s *commonService) loadBackend(ctx context.Context, providerType, secretID string) (backend.UploaderDownloader, error) {
	// get the OCI provider from the map
	p, ok := s.backends[providerType]
	if !ok || p == nil {
		return nil, kerrors.NotFound("backend provider", fmt.Sprintf("backend %q not found", providerType))
	}

	s.log.Infow("msg", "selected provider", "provider", providerType)

	// Retrieve the OCI backend from where to download the file
	backend, err := p.FromCredentials(ctx, secretID)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve backend: %w", err)
	}

	return backend, nil
}

type NewOpt func(s *commonService)

func WithLogger(logger log.Logger) NewOpt {
	return func(s *commonService) {
		s.log = servicelogger.ScopedHelper(logger, "service")
	}
}

func WithAuditDispatcher(d *AuditDispatcher) NewOpt {
	return func(s *commonService) {
		s.audit = d
	}
}

// WithStagingDir sets the local directory where uploads and downloads are
// spilled and verified before being forwarded. It must point at a writable
// volume dedicated to this pod; there is no default, so a transfer fails loudly
// rather than silently staging somewhere unintended.
func WithStagingDir(dir string) NewOpt {
	return func(s *commonService) {
		s.stagingDir = dir
	}
}

// WithPaceHook installs a per-chunk pacing callback for transfer-pace tests.
// Production wiring never sets it: the callback runs on every chunk of every
// transfer, so anything but a nil default would sit on the streaming hot path.
func WithPaceHook(hook func(transferred int64)) NewOpt {
	return func(s *commonService) {
		s.paceHook = hook
	}
}

func newCommonService(backends backend.Providers, opts ...NewOpt) *commonService {
	s := &commonService{
		log:      servicelogger.EmptyLogger(),
		backends: backends,
	}

	for _, opt := range opts {
		opt(s)
	}

	return s
}

// errStorageAccessDenied is the message that a client gets when the storage refuses the
// credentials of the CAS backend. It names the storage, not the token of the client.
const errStorageAccessDenied = "the CAS backend can't access its storage"

// storageErr reports err, a failure of the storage backend, to Sentry and returns the
// error to send to the client. A storage that refuses the credentials of the backend
// gives FailedPrecondition: the request fails again until the backend is fixed, so the
// client must not send it again. It is not PermissionDenied, because the token of the
// client is valid. Any other failure is masked as an internal error.
func (s *commonService) storageErr(ctx context.Context, err error) error {
	if backend.IsAccessDenied(err) {
		servicelogger.LogAndReportErr(ctx, err, s.log)
		return status.Error(codes.FailedPrecondition, errStorageAccessDenied)
	}

	return servicelogger.LogAndMaskErr(ctx, err, s.log)
}

// isClientDisconnect returns true if the error indicates the client has disconnected.
// This includes context cancellation, gRPC canceled status, and network-level
// errors such as "connection reset by peer" and "broken pipe".
func isClientDisconnect(err error) bool {
	if err == nil {
		return false
	}

	// Context cancellation (e.g. client canceled the request)
	if errors.Is(err, context.Canceled) {
		return true
	}

	// gRPC canceled status (client disconnect in gRPC streaming)
	if status.Code(err) == codes.Canceled {
		return true
	}

	// Network-level disconnects: connection reset by peer, broken pipe
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return true
	}

	return false
}
