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

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	v1 "github.com/chainloop-dev/chainloop/app/artifact-cas/api/cas/v1"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	backend "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/mocks"
	"github.com/getsentry/sentry-go"
	"github.com/go-kratos/kratos/v2/log"
	jwtMiddleware "github.com/go-kratos/kratos/v2/middleware/auth/jwt"
	grpc_middleware "github.com/grpc-ecosystem/go-grpc-middleware"
	grpc_auth "github.com/grpc-ecosystem/go-grpc-middleware/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/genproto/googleapis/bytestream"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func (s *bytestreamSuite) TestWrite() {
	ctx := s.upCtx

	s.T().Run("Unauthorized", func(t *testing.T) {
		ctx := metadata.NewOutgoingContext(ctx, metadata.Pairs("unauthenticated", "true"))
		stream, err := s.client.Write(ctx)
		s.NoError(err)
		// Send may race with the server closing the stream; ignore its error
		_ = stream.Send(&bytestream.WriteRequest{})
		_, err = stream.CloseAndRecv()
		assertGRPCError(t, err, codes.Unauthenticated, "missing authentication")
	})

	s.T().Run("Invalid Role", func(t *testing.T) {
		ctx := metadata.NewOutgoingContext(
			context.Background(), metadata.Pairs("role", "downloader"),
		)

		stream, err := s.client.Write(ctx)
		s.NoError(err)
		_ = stream.Send(&bytestream.WriteRequest{})
		_, err = stream.CloseAndRecv()
		assertGRPCError(t, err, codes.Unauthenticated, "invalid role")
	})

	s.T().Run("missing resource name", func(t *testing.T) {
		stream, err := s.client.Write(ctx)
		s.NoError(err)
		_ = stream.Send(&bytestream.WriteRequest{})
		_, err = stream.CloseAndRecv()
		assertGRPCError(t, err, codes.InvalidArgument, "resourceName must be set")
	})

	s.T().Run("wrong resource name", func(t *testing.T) {
		stream, err := s.client.Write(ctx)
		s.NoError(err)
		_ = stream.Send(&bytestream.WriteRequest{ResourceName: "wrong"})
		_, err = stream.CloseAndRecv()
		assertGRPCError(t, err, codes.InvalidArgument, "resourceName must be set")
	})

	s.T().Run("max size exceeded", func(t *testing.T) {
		ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("role", "uploader", "max-bytes", "8"))
		s.ociBackend.On("Exists", mock.Anything, s.resource.Digest).Return(false, nil)

		stream, err := s.client.Write(ctx)
		s.NoError(err)
		s.NoError(stream.Send(&bytestream.WriteRequest{
			ResourceName: encodeResource(s.T(), s.resource),
			Data:         []byte("hello"),
		}))
		s.NoError(stream.Send(&bytestream.WriteRequest{
			ResourceName: encodeResource(s.T(), s.resource),
			Data:         []byte("chainloop"),
		}))

		_, err = stream.CloseAndRecv()
		assertGRPCError(t, err, codes.ResourceExhausted, "max size of upload exceeded")
	})
}

// NOTE: separated test cases for each error case to make sure the context and stubs are re-set
func (s *bytestreamSuite) TestWriteExist() {
	s.ociBackend.On("Exists", mock.Anything, s.resource.Digest).Return(true, nil)
	s.ociBackend.On("Describe", mock.Anything, s.resource.Digest).Return(&v1.CASResource{
		FileName: s.resource.FileName, Digest: s.resource.Digest, Size: 1024,
	}, nil)

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), s.resource),
	}))

	got, err := stream.CloseAndRecv()
	s.NoError(err)
	s.Equal(int64(0), got.CommittedSize)

	// a skipped upload event is emitted with the stored size
	s.Require().Len(s.audit.published, 1)
	info := decodeArtifactEvent(s.T(), s.audit.published[0])
	s.True(info.Skipped)
	s.Equal(s.resource.Digest, info.Digest)
	s.Equal(int64(1024), info.SizeBytes)
	s.Equal(s.resource.FileName, info.FileName)
}

func (s *bytestreamSuite) TestWriteExistDescribeFails() {
	s.ociBackend.On("Exists", mock.Anything, s.resource.Digest).Return(true, nil)
	s.ociBackend.On("Describe", mock.Anything, s.resource.Digest).Return(nil, errors.New("describe failed"))

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), s.resource),
	}))

	_, err = stream.CloseAndRecv()
	s.NoError(err)

	// the event is still emitted, with unknown (0) size
	s.Require().Len(s.audit.published, 1)
	info := decodeArtifactEvent(s.T(), s.audit.published[0])
	s.True(info.Skipped)
	s.Equal(int64(0), info.SizeBytes)
}

func (s *bytestreamSuite) TestWriteExistInternalTraffic() {
	// internal control plane traffic emits no events nor extra Describe calls
	s.ociBackend.On("Exists", mock.Anything, s.resource.Digest).Return(true, nil)

	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("role", "uploader", "source-internal", "true"))
	stream, err := s.client.Write(ctx)
	s.NoError(err)
	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), s.resource),
	}))

	_, err = stream.CloseAndRecv()
	s.NoError(err)
	s.Empty(s.audit.published)
	s.ociBackend.AssertNotCalled(s.T(), "Describe")
}

func (s *bytestreamSuite) TestWriteOK() {
	data := []byte("hello world")
	resource := resourceWithDigest(data, "skynet.exe")
	s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, nil)
	s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(nil)

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	// Multiple chunks
	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), resource),
		Data:         data[:5],
	}))

	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), resource),
		Data:         data[5:],
	}))

	got, err := stream.CloseAndRecv()
	s.NoError(err)
	s.Equal(int64(len(data)), got.CommittedSize)

	// an upload event is emitted with the uploaded size
	s.Require().Len(s.audit.published, 1)
	info := decodeArtifactEvent(s.T(), s.audit.published[0])
	s.False(info.Skipped)
	s.Equal(resource.Digest, info.Digest)
	s.Equal(int64(len(data)), info.SizeBytes)
	s.Equal(resource.FileName, info.FileName)
}

// otherDigest is a digest a scoped token is not authorized for
const otherDigest = "7d865e959b2466918c9863afca942d0fb89d7c9ac0c99bafc3749504ded97730"

func (s *bytestreamSuite) TestWriteAuthorizedDigest() {
	data := []byte("hello world")
	resource := resourceWithDigest(data, "skynet.exe")

	testCases := []struct {
		name             string
		authorizedDigest string
		wantErr          bool
	}{
		{name: "token scoped to the digest", authorizedDigest: "sha256:" + resource.Digest},
		{name: "token scoped to another digest", authorizedDigest: "sha256:" + otherDigest, wantErr: true},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// the mock fails the test on any backend call for a forbidden digest
			if !tc.wantErr {
				s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, nil)
				s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(nil)
			}

			ctx := metadata.AppendToOutgoingContext(s.upCtx, "authorized-digest", tc.authorizedDigest)
			stream, err := s.client.Write(ctx)
			s.Require().NoError(err)
			_ = stream.Send(&bytestream.WriteRequest{
				ResourceName: encodeResource(s.T(), resource),
				Data:         data,
			})

			got, err := stream.CloseAndRecv()
			if tc.wantErr {
				assertGRPCError(s.T(), err, codes.PermissionDenied, "not authorized for this digest")
				s.Empty(s.audit.published)
				return
			}

			s.Require().NoError(err)
			s.Equal(int64(len(data)), got.CommittedSize)
		})
	}
}

func (s *bytestreamSuite) TestWriteStorageErrors() {
	data := []byte("hello world")
	resource := resourceWithDigest(data, "skynet.exe")
	accessDenied := fmt.Errorf("uploading the artifact: %w", backend.NewErrAccessDenied(errors.New("403 Forbidden")))

	testCases := []struct {
		name      string
		existsErr error
		uploadErr error
		wantCode  codes.Code
		wantMsg   string
	}{
		{
			name:      "upload error is masked",
			uploadErr: errors.New("error uploading"),
			wantCode:  codes.Internal,
		},
		{
			name:      "upload access denied tells the client the cause",
			uploadErr: accessDenied,
			wantCode:  codes.FailedPrecondition,
			wantMsg:   errStorageAccessDenied,
		},
		{
			name:      "lookup access denied tells the client the cause",
			existsErr: accessDenied,
			wantCode:  codes.FailedPrecondition,
			wantMsg:   errStorageAccessDenied,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, tc.existsErr)
			if tc.existsErr == nil {
				s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(tc.uploadErr)
			}

			stream, err := s.client.Write(s.upCtx)
			s.Require().NoError(err)
			// Send may race with the server closing the stream; ignore its error
			_ = stream.Send(&bytestream.WriteRequest{
				ResourceName: encodeResource(s.T(), resource),
				Data:         data,
			})

			_, err = stream.CloseAndRecv()
			assertGRPCError(s.T(), err, tc.wantCode, tc.wantMsg)
			// the storage error is reported to Sentry
			s.Len(s.sentry.recorded(), 1)
			// failed uploads emit no events
			s.Empty(s.audit.published)
		})
	}
}

// TestWriteBufferedMultiChunkIntegrity: an OCI-backed multi-chunk upload is
// reassembled byte-for-byte and the backend receives content whose sha256
// matches the declared digest.
func (s *bytestreamSuite) TestWriteBufferedMultiChunkIntegrity() {
	content := []byte("chainloop attestation payload spanning multiple stream chunks")
	resource := resourceWithDigest(content, "artifact.bin")

	received := make(chan []byte, 1)
	s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, nil)
	s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(nil).Run(func(args mock.Arguments) {
		got, err := io.ReadAll(args.Get(1).(io.Reader))
		s.NoError(err)
		received <- got
	})

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	sendInChunks(s.T(), stream, encodeResource(s.T(), resource), content, 9)

	got, err := stream.CloseAndRecv()
	s.NoError(err)
	s.Equal(int64(len(content)), got.CommittedSize)

	gotBytes := <-received
	s.Equal(content, gotBytes)
	s.Equal(resource.Digest, sha256Hex(gotBytes), "backend content digest must match the declared digest")
}

// TestWriteBufferedFinishWriteWithData: the buffered/OCI path must also store a
// trailing chunk carried on a finish_write=true message, not drop it.
func (s *bytestreamSuite) TestWriteBufferedFinishWriteWithData() {
	content := []byte("hello world")
	resource := resourceWithDigest(content, "artifact.bin")

	received := make(chan []byte, 1)
	s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, nil)
	s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(nil).Run(func(args mock.Arguments) {
		got, err := io.ReadAll(args.Get(1).(io.Reader))
		s.NoError(err)
		received <- got
	})

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	rb := encodeResource(s.T(), resource)
	s.NoError(stream.Send(&bytestream.WriteRequest{ResourceName: rb, Data: content[:5]}))
	s.NoError(stream.Send(&bytestream.WriteRequest{ResourceName: rb, Data: content[5:], FinishWrite: true}))

	got, err := stream.CloseAndRecv()
	s.NoError(err)
	s.Equal(int64(len(content)), got.CommittedSize)
	s.Equal(content, <-received)
}

// TestWriteBufferedBackendResetNotTreatedAsDisconnect: the buffered/OCI path
// masks a backend-side failure wrapping a network reset as Internal, never
// mistaking it for a client disconnect (which would falsely report success).
func (s *bytestreamSuite) TestWriteBufferedBackendResetNotTreatedAsDisconnect() {
	data := []byte("hello world")
	resource := resourceWithDigest(data, "artifact.bin")
	s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, nil)
	s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).
		Return(fmt.Errorf("connection to registry failed: %w", syscall.ECONNRESET))

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), resource),
		Data:         data,
	}))

	_, err = stream.CloseAndRecv()
	// "server error" is the masked message; a buggy disconnect path would return
	// nil and surface a gRPC "cardinality violation" instead.
	assertGRPCError(s.T(), err, codes.Internal, "server error")
	s.Empty(s.audit.published)
}

// TestWriteBufferedBackendCanceledNotTreatedAsDisconnect: same guard for an
// Upload error wrapping context.Canceled originating backend-side.
func (s *bytestreamSuite) TestWriteBufferedBackendCanceledNotTreatedAsDisconnect() {
	data := []byte("hello world")
	resource := resourceWithDigest(data, "artifact.bin")
	s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(false, nil)
	s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).
		Return(fmt.Errorf("registry deadline: %w", context.Canceled))

	stream, err := s.client.Write(s.upCtx)
	s.NoError(err)
	s.NoError(stream.Send(&bytestream.WriteRequest{
		ResourceName: encodeResource(s.T(), resource),
		Data:         data,
	}))

	_, err = stream.CloseAndRecv()
	assertGRPCError(s.T(), err, codes.Internal, "server error")
	s.Empty(s.audit.published)
}

func (s *bytestreamSuite) TestRead() {
	ctx := s.downCtx

	s.T().Run("Unauthorized", func(t *testing.T) {
		ctx := metadata.NewOutgoingContext(ctx, metadata.Pairs("unauthenticated", "true"))
		reader, err := s.client.Read(ctx, &bytestream.ReadRequest{})
		s.NoError(err)
		_, err = reader.Recv()
		assertGRPCError(t, err, codes.Unauthenticated, "missing authentication")
	})

	s.T().Run("Invalid Role", func(t *testing.T) {
		reader, err := s.client.Read(s.upCtx, &bytestream.ReadRequest{})
		s.NoError(err)
		_, err = reader.Recv()
		assertGRPCError(t, err, codes.Unauthenticated, "invalid role")
	})

	s.T().Run("missing resource name", func(t *testing.T) {
		reader, err := s.client.Read(ctx, &bytestream.ReadRequest{})
		s.NoError(err)
		_, err = reader.Recv()
		assertGRPCError(t, err, codes.InvalidArgument, "empty resource name")
	})
}

func (s *bytestreamSuite) TestReadStorageErrors() {
	testCases := []struct {
		name        string
		downloadErr error
		wantCode    codes.Code
		wantMsg     string
		// wantReported means the error is reported to Sentry
		wantReported bool
	}{
		{
			name:         "download error is masked",
			downloadErr:  errors.New("error downloading"),
			wantCode:     codes.Internal,
			wantReported: true,
		},
		{
			name:         "download access denied tells the client the cause",
			downloadErr:  fmt.Errorf("downloading the artifact: %w", backend.NewErrAccessDenied(errors.New("403 Forbidden"))),
			wantCode:     codes.FailedPrecondition,
			wantMsg:      errStorageAccessDenied,
			wantReported: true,
		},
		{
			name:        "missing artifact is a client error",
			downloadErr: fmt.Errorf("downloading the artifact: %w", backend.NewErrNotFound("artifact")),
			wantCode:    codes.NotFound,
			wantMsg:     "artifact not found",
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.ociBackend.On("Download", mock.Anything, mock.Anything, otherDigest).Return(tc.downloadErr)

			reader, err := s.client.Read(s.downCtx, &bytestream.ReadRequest{ResourceName: otherDigest})
			s.Require().NoError(err)

			_, err = reader.Recv()
			assertGRPCError(s.T(), err, tc.wantCode, tc.wantMsg)
			if tc.wantReported {
				s.Len(s.sentry.recorded(), 1)
			} else {
				s.Empty(s.sentry.recorded())
			}
			s.Empty(s.audit.published)
		})
	}
}

// The mock fails the test on any backend call made for a malformed digest.
func (s *bytestreamSuite) TestReadInvalidDigest() {
	testCases := []struct {
		name   string
		digest string
	}{
		{name: "too short", digest: "deadbeef"},
		{name: "not hexadecimal", digest: strings.Repeat("z", 64)},
		{name: "path traversal", digest: "../" + otherDigest},
		{name: "with the algorithm prefix", digest: "sha256:" + otherDigest},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// an unexpected backend call stops the handler without a reply, so do not wait forever
			ctx, cancel := context.WithTimeout(s.downCtx, 5*time.Second)
			defer cancel()
			reader, err := s.client.Read(ctx, &bytestream.ReadRequest{ResourceName: tc.digest})
			s.Require().NoError(err)

			_, err = reader.Recv()
			assertGRPCError(s.T(), err, codes.InvalidArgument, "invalid digest")
			s.Empty(s.sentry.recorded())
		})
	}
}

func (s *bytestreamSuite) TestDownloadOk() {
	const digest = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
	s.ociBackend.On("Download", mock.Anything, mock.Anything, digest).
		Return(nil).Run(func(args mock.Arguments) {
		buf := bytes.NewBuffer([]byte("hello world"))
		_, err := io.Copy(args.Get(1).(io.Writer), buf)
		s.NoError(err)
	})

	reader, err := s.client.Read(s.downCtx, &bytestream.ReadRequest{ResourceName: digest})
	s.NoError(err)

	// receive the data, it should contain all of it since the buffer is server side is 1MB
	got, err := reader.Recv()
	s.NoError(err)
	s.Equal("hello world", string(got.Data))
	// EOF
	got, err = reader.Recv()
	s.ErrorIs(err, io.EOF)
	s.Nil(got)

	// a download event is emitted with the transferred size
	s.Require().Len(s.audit.published, 1)
	info := decodeArtifactEvent(s.T(), s.audit.published[0])
	s.Equal(digest, info.Digest)
	s.Equal(int64(len("hello world")), info.SizeBytes)
	s.False(info.Skipped)
}

func (s *bytestreamSuite) TestReadAuthorizedDigest() {
	const digest = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"

	testCases := []struct {
		name             string
		authorizedDigest string
		wantErr          bool
	}{
		{name: "token scoped to the digest", authorizedDigest: "sha256:" + digest},
		{name: "token scoped to another digest", authorizedDigest: "sha256:" + otherDigest, wantErr: true},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// the mock fails the test on a download of a forbidden digest
			if !tc.wantErr {
				s.ociBackend.On("Download", mock.Anything, mock.Anything, digest).
					Return(nil).Run(func(args mock.Arguments) {
					_, err := io.WriteString(args.Get(1).(io.Writer), "hello world")
					s.NoError(err)
				})
			}

			ctx := metadata.AppendToOutgoingContext(s.downCtx, "authorized-digest", tc.authorizedDigest)
			reader, err := s.client.Read(ctx, &bytestream.ReadRequest{ResourceName: digest})
			s.Require().NoError(err)

			got, err := reader.Recv()
			if tc.wantErr {
				assertGRPCError(s.T(), err, codes.PermissionDenied, "not authorized for this digest")
				s.Empty(s.audit.published)
				return
			}

			s.Require().NoError(err)
			s.Equal("hello world", string(got.Data))
		})
	}
}

func (s *bytestreamSuite) TestDownloadFoundMistmathedDigest() {
	s.ociBackend.On("Download", mock.Anything, mock.Anything, otherDigest).
		Return(nil).Run(func(args mock.Arguments) {
		buf := bytes.NewBuffer([]byte("hello world"))
		_, err := io.Copy(args.Get(1).(io.Writer), buf)
		s.NoError(err)
	})

	reader, err := s.client.Read(s.downCtx, &bytestream.ReadRequest{ResourceName: otherDigest})
	s.NoError(err)

	// The content is verified on disk before anything is sent, so the very first
	// Recv reports the mismatch and no data ever reaches the client.
	got, err := reader.Recv()
	assertGRPCError(s.T(), err, codes.DataLoss, "does not match the requested digest")
	s.Nil(got)
	// tampered downloads emit no events
	s.Empty(s.audit.published)
}

func assertGRPCError(t *testing.T, err error, code codes.Code, errMsg string) {
	grpcStatus, _ := status.FromError(err)
	assert.Equal(t, code, grpcStatus.Code())
	assert.ErrorContains(t, err, errMsg)
}

func TestBytestreamSuite(t *testing.T) {
	suite.Run(t, new(bytestreamSuite))
}

type bytestreamSuite struct {
	suite.Suite
	conn       *grpc.ClientConn
	srv        *grpc.Server
	client     bytestream.ByteStreamClient
	ociBackend *mocks.UploaderDownloader
	// ociProvider builds ociBackend; tests assert how often credentials are loaded
	ociProvider *mocks.Provider
	// streamingBackend is the backend reachable via the "backend-streaming"
	// metadata.
	streamingBackend *mocks.UploaderDownloader
	resource         *v1.CASResource
	audit            *fakePublisher
	upCtx            context.Context
	downCtx          context.Context
	// sentry records the events that the server reports to Sentry
	sentry *sentryRecorder
	// stagingDir is the per-test staging directory (uploads and downloads) the
	// service is configured with, so tests can assert it is left clean or make
	// it unavailable.
	stagingDir string
}

// Run after each test
func (s *bytestreamSuite) TearDownTest() {
	s.conn.Close()
	// GracefulStop blocks until in-flight handlers return, unlike Stop which only
	// signals cancellation. Closing the connection above cancels them, so this drains
	// promptly. It matters because a Write handler unwinding after a client disconnect
	// still removes its staging file: without waiting, that cleanup can race the
	// per-test TempDir RemoveAll and fail it with "directory not empty".
	s.srv.GracefulStop()
}

// SetupSubTest and TearDownSubTest give every s.Run subtest its own server,
// backend mocks and staging directory, so table-driven cases stay isolated.
func (s *bytestreamSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *bytestreamSuite) TearDownSubTest() {
	s.TearDownTest()
}

func (s *bytestreamSuite) SetupTest() {
	s.setup()
}

// setup starts the server with the default options plus opts
func (s *bytestreamSuite) setup(opts ...NewOpt) {
	const backendType = "backend-type"
	// 1 MB buffer
	l := bufconn.Listen(1 << 20)
	s.sentry = newSentryRecorder(s.T())
	server := grpc.NewServer(
		grpc.ChainStreamInterceptor(
			s.sentry.streamServerInterceptor,
			grpc_auth.StreamServerInterceptor(
				func(ctx context.Context) (context.Context, error) {
					md, _ := metadata.FromIncomingContext(ctx)
					// Simulate unauthenticated
					if v := md.Get("unauthenticated"); len(v) > 0 {
						return ctx, nil
					}

					claims := &casJWT.Claims{
						StoredSecretID: "secret-id", BackendType: backendType, OrgID: testOrgID,
					}
					// Route to the streaming-capable backend when requested so
					// the same suite can exercise both the buffered (OCI) and
					// streaming (object-store) code paths.
					if v := md.Get("backend-streaming"); len(v) > 0 {
						claims.BackendType = streamingBackendType
					}
					if v := md.Get("org-id"); len(v) > 0 {
						claims.OrgID = v[0]
					}
					if v := md.Get("authorized-digest"); len(v) > 0 {
						claims.Digest = v[0]
					}
					if v := md.Get("source-internal"); len(v) > 0 {
						claims.SourceInternal = true
					}
					if v := md.Get("project-id"); len(v) > 0 {
						claims.ProjectID = v[0]
					}
					if maxBytes := md.Get("max-bytes"); len(maxBytes) > 0 {
						parsedMaxBytes, err := strconv.ParseInt(maxBytes[0], 10, 64)
						require.NoError(s.T(), err)
						claims.MaxBytes = parsedMaxBytes
					}

					if roles := md.Get("role"); len(roles) > 0 {
						switch roles[0] {
						case "downloader":
							claims.Role = casJWT.Downloader
						case "uploader":
							claims.Role = casJWT.Uploader
						}
					}

					return jwtMiddleware.NewContext(ctx, claims), nil
				},
			),
		),
	)
	ociBackendProvider := mocks.NewProvider(s.T())
	ociBackend := mocks.NewUploaderDownloader(s.T())
	ociBackendProvider.On("FromCredentials", mock.Anything, mock.Anything).Maybe().Return(ociBackend, nil)

	// A second, object-store-like backend reachable via the "backend-streaming"
	// metadata that tests can set expectations on.
	streamingBackend := mocks.NewUploaderDownloader(s.T())
	streamingBackendProvider := mocks.NewProvider(s.T())
	streamingBackendProvider.On("FromCredentials", mock.Anything, mock.Anything).Maybe().
		Return(streamingBackend, nil)

	s.audit = &fakePublisher{}
	s.stagingDir = s.T().TempDir()
	bytestream.RegisterByteStreamServer(
		server,
		NewByteStreamService(backend.Providers{
			backendType:          ociBackendProvider,
			streamingBackendType: streamingBackendProvider,
		}, append([]NewOpt{WithLogger(log.DefaultLogger), WithAuditDispatcher(newTestDispatcher(s.audit)), WithStagingDir(s.stagingDir)}, opts...)...),
	)
	go func() {
		_ = server.Serve(l)
	}()

	conn, err := grpc.DialContext(context.Background(), "bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return l.Dial()
		}), grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(s.T(), err)

	s.srv = server
	s.conn = conn
	s.ociBackend = ociBackend
	s.ociProvider = ociBackendProvider
	s.streamingBackend = streamingBackend
	s.client = bytestream.NewByteStreamClient(conn)
	s.resource = &v1.CASResource{
		Digest: "deadbeef", FileName: "skynet.exe",
	}

	s.upCtx = metadata.NewOutgoingContext(context.Background(), metadata.Pairs("role", "uploader"))
	s.downCtx = metadata.NewOutgoingContext(context.Background(), metadata.Pairs("role", "downloader"))
}

// encodedResource returns a base64-encoded v1.UploadResource which wraps both the digest and fileName
func encodeResource(t *testing.T, r *v1.CASResource) string {
	var encodedResource bytes.Buffer
	enc := gob.NewEncoder(&encodedResource)
	err := enc.Encode(r)
	require.NoError(t, err)

	return base64.StdEncoding.EncodeToString(encodedResource.Bytes())
}

// sentryRecorder gives each stream a Sentry hub that records the reported events.
type sentryRecorder struct {
	hub    *sentry.Hub
	mu     sync.Mutex
	events []*sentry.Event
}

func newSentryRecorder(t *testing.T) *sentryRecorder {
	r := &sentryRecorder{}
	client, err := sentry.NewClient(sentry.ClientOptions{
		BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.events = append(r.events, event)
			return nil
		},
	})
	require.NoError(t, err)
	r.hub = sentry.NewHub(client, sentry.NewScope())

	return r
}

func (r *sentryRecorder) recorded() []*sentry.Event {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]*sentry.Event(nil), r.events...)
}

func (r *sentryRecorder) streamServerInterceptor(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	wrapped := grpc_middleware.WrapServerStream(ss)
	wrapped.WrappedContext = sentry.SetHubOnContext(ss.Context(), r.hub)

	return handler(srv, wrapped)
}
