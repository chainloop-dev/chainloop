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

	v1 "github.com/chainloop-dev/chainloop/app/artifact-cas/api/cas/v1"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	backend "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/errors"
)

var resourceTracer = otelx.Tracer("chainloop-cas", "cas/service/resource")

type ResourceService struct {
	v1.UnimplementedResourceServiceServer
	*commonService
}

func NewResourceService(bp backend.Providers, opts ...NewOpt) *ResourceService {
	return &ResourceService{
		commonService: newCommonService(bp, opts...),
	}
}

// Return the metadata if an artifact referenced by its content digest
func (s *ResourceService) Describe(ctx context.Context, req *v1.ResourceServiceDescribeRequest) (*v1.ResourceServiceDescribeResponse, error) {
	ctx, span := otelx.Start(ctx, resourceTracer, "ResourceService.Describe")
	defer span.End()

	info, err := casJWT.InfoFromAuth(ctx)
	if err != nil {
		return nil, err
	}

	// Only downloader tokens are allowed
	if err := info.CheckRole(casJWT.Downloader); err != nil {
		return nil, errors.Unauthorized("service", err.Error())
	}

	// A token scoped to a digest can only describe that digest
	if err := info.CheckDigest(req.Digest); err != nil {
		return nil, errors.Forbidden("service", err.Error())
	}

	b, err := s.loadBackend(ctx, info.BackendType, info.StoredSecretID)
	if err != nil && errors.IsNotFound(err) {
		return nil, err
	} else if err != nil {
		return nil, s.storageErr(ctx, err)
	}

	res, err := b.Describe(ctx, req.Digest)

	var hasReceipt bool
	if info.ProjectID != "" {
		if err == nil {
			hasReceipt, err = b.HasReceipt(ctx, info.ProjectID, req.Digest)
		}
		// Without this, a cached entry would make the CAS skip the upload that saves the receipt again
		if !hasReceipt {
			s.dropExistence(ctx, s.existenceKey(info, req.Digest))
		}
	}

	if err != nil && backend.IsNotFound(err) {
		return nil, errors.NotFound("not found", err.Error())
	} else if err != nil {
		return nil, s.storageErr(ctx, err)
	}

	return &v1.ResourceServiceDescribeResponse{
		Result:     &v1.CASResource{Digest: res.Digest, FileName: res.FileName, Size: res.Size},
		HasReceipt: hasReceipt,
	}, nil
}
