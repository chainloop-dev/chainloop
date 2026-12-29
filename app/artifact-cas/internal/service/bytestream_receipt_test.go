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

package service

import (
	"errors"

	v1 "github.com/chainloop-dev/chainloop/app/artifact-cas/api/cas/v1"
	backend "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"
)

const (
	receiptProjectA = "0a7f3a52-51c5-4d0c-8a55-3c1f6cf4a001"
	receiptProjectB = "0a7f3a52-51c5-4d0c-8a55-3c1f6cf4b002"
)

// A project gets a receipt only after the CAS verified all the bytes that it sent.
func (s *bytestreamSuite) TestWriteReceipt() {
	data := []byte("hello world")
	resource := resourceWithDigest(data, "skynet.exe")

	testCases := []struct {
		name       string
		exists     bool
		hasReceipt bool
		receiptErr error
		data       []byte
		saveErr    error
		wantUpload bool
		wantSave   bool
		wantSize   int64
		wantCode   codes.Code
	}{
		{name: "new artifact", data: data, wantUpload: true, wantSave: true, wantSize: 11},
		{name: "stored artifact and no receipt", exists: true, data: data, wantSave: true, wantSize: 11},
		{name: "stored artifact and receipt", exists: true, hasReceipt: true, data: data},
		{name: "receipt lookup fails", exists: true, receiptErr: errors.New("timeout"), data: data, wantSave: true, wantSize: 11},
		{name: "stored artifact and other content", exists: true, data: []byte("a guess"), wantCode: codes.InvalidArgument},
		{name: "stored artifact and part of the content", exists: true, data: data[:5], wantCode: codes.InvalidArgument},
		{name: "stored artifact and no content", exists: true, wantCode: codes.InvalidArgument},
		{name: "new artifact and other content", data: []byte("a guess"), wantCode: codes.InvalidArgument},
		{name: "receipt can not be saved", data: data, saveErr: errors.New("boom"), wantUpload: true, wantSave: true, wantCode: codes.Internal},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			// A call with no expectation fails the test
			s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(tc.exists, nil)
			if tc.exists {
				s.ociBackend.On("HasReceipt", mock.Anything, receiptProjectA, resource.Digest).Return(tc.hasReceipt, tc.receiptErr)
			}
			if tc.hasReceipt {
				s.ociBackend.On("Describe", mock.Anything, resource.Digest).Return(&v1.CASResource{Digest: resource.Digest, Size: 11}, nil)
			}
			if tc.wantUpload {
				s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(nil).Once()
			}
			if tc.wantSave {
				s.ociBackend.On("SaveReceipt", mock.Anything, receiptProjectA, resource.Digest).Return(tc.saveErr).Once()
			}

			got, err := s.write(uploaderCtx("project-id", receiptProjectA), resource, tc.data)
			if tc.wantCode != codes.OK {
				assertGRPCError(s.T(), err, tc.wantCode, "")
				s.Empty(s.audit.published)
				return
			}

			s.Require().NoError(err)
			s.Equal(tc.wantSize, got.CommittedSize)
			s.Require().Len(s.audit.published, 1)
			s.Equal(tc.exists, decodeArtifactEvent(s.T(), s.audit.published[0]).Skipped)
		})
	}
}

// The client controls the resource name. It must not let the client write a receipt.
func (s *bytestreamSuite) TestWriteCanNotForgeReceipt() {
	data := []byte("hello world")
	digest := resourceWithDigest(data, "").Digest
	receiptName, err := backend.ReceiptName(receiptProjectA, digest)
	s.Require().NoError(err)

	s.Run("digest that looks like a receipt", func() {
		s.ociBackend.On("Exists", mock.Anything, receiptName).Maybe().Return(false, nil)
		_, err := s.write(uploaderCtx(), &v1.CASResource{Digest: receiptName, FileName: "f"}, data)
		s.Error(err)
	})

	s.Run("file name that looks like a receipt", func() {
		resource := &v1.CASResource{Digest: digest, FileName: receiptName}
		s.ociBackend.On("Exists", mock.Anything, digest).Return(false, nil)
		s.ociBackend.On("Upload", mock.Anything, mock.Anything, resource).Return(nil)
		_, err := s.write(uploaderCtx(), resource, data)
		s.NoError(err)
	})
}

// The cached answer of one project must not let another project skip its upload.
func (s *bytestreamSuite) TestExistenceCacheIsPerProject() {
	s.withExistenceCache()
	data := []byte("hello world")
	resource := resourceWithDigest(data, "skynet.exe")
	s.ociBackend.On("Exists", mock.Anything, resource.Digest).Return(true, nil)
	s.ociBackend.On("Describe", mock.Anything, resource.Digest).Maybe().Return(&v1.CASResource{Digest: resource.Digest, Size: 11}, nil)
	for _, p := range []string{receiptProjectA, receiptProjectB} {
		s.ociBackend.On("HasReceipt", mock.Anything, p, resource.Digest).Return(false, nil).Once()
		s.ociBackend.On("SaveReceipt", mock.Anything, p, resource.Digest).Return(nil).Once()
	}

	// A token with no project fills the cache first
	_, err := s.write(uploaderCtx(), resource, nil)
	s.Require().NoError(err)

	for _, p := range []string{receiptProjectA, receiptProjectB} {
		for _, wantSize := range []int64{11, 0} {
			got, err := s.write(uploaderCtx("project-id", p), resource, data)
			s.Require().NoError(err)
			s.Equal(wantSize, got.CommittedSize)
		}
	}
}
