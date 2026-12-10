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

package backend

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/aws/smithy-go"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// ErrAccessDenied tells that the storage refused the credentials of the backend,
// for example because the storage policy does not give them the permission
type ErrAccessDenied struct {
	err error
}

func NewErrAccessDenied(err error) ErrAccessDenied {
	return ErrAccessDenied{err}
}

func (e ErrAccessDenied) Error() string {
	return fmt.Sprintf("access to the storage denied: %v", e.err)
}

func (e ErrAccessDenied) Unwrap() error {
	return e.err
}

// awsAccessDeniedCodes are the AWS error codes of a request that the credentials can not do.
// "Forbidden" is the code of a 403 response that has no body, such as a HeadObject response.
var awsAccessDeniedCodes = map[string]struct{}{
	"AccessDenied":          {},
	"AccessDeniedException": {},
	"Forbidden":             {},
}

// IsAccessDenied reports whether err tells that the storage refused the credentials
// of the backend. It knows ErrAccessDenied and the 403 errors of the storage SDKs
// that the backends use: AWS (S3, STS), Azure Blob Storage and OCI registries.
// Such an error does not change when the request is sent again.
func IsAccessDenied(err error) bool {
	if err == nil {
		return false
	}

	if errors.As(err, &ErrAccessDenied{}) {
		return true
	}

	// AWS SDK
	if httpErr, ok := errors.AsType[interface {
		error
		HTTPStatusCode() int
	}](err); ok && httpErr.HTTPStatusCode() == http.StatusForbidden {
		return true
	}
	if apiErr, ok := errors.AsType[smithy.APIError](err); ok {
		if _, denied := awsAccessDeniedCodes[apiErr.ErrorCode()]; denied {
			return true
		}
	}

	// Azure SDK
	if azErr, ok := errors.AsType[*azcore.ResponseError](err); ok && azErr.StatusCode == http.StatusForbidden {
		return true
	}

	// OCI registries
	if ociErr, ok := errors.AsType[*transport.Error](err); ok && ociErr.StatusCode == http.StatusForbidden {
		return true
	}

	return false
}

type ErrNotFound struct {
	entity string
}

func NewErrNotFound(entity string) ErrNotFound {
	return ErrNotFound{entity}
}

func (e ErrNotFound) Error() string {
	return fmt.Sprintf("%s not found", e.entity)
}

func IsNotFound(err error) bool {
	return errors.As(err, &ErrNotFound{})
}

type ErrUploadSizeExceeded struct {
	want int64
	max  int64
}

func NewErrUploadSizeExceeded(want, maxSize int64) ErrUploadSizeExceeded {
	return ErrUploadSizeExceeded{want: want, max: maxSize}
}

func (e ErrUploadSizeExceeded) Error() string {
	return fmt.Sprintf("max size of upload exceeded: want=%d, max=%d", e.want, e.max)
}

func IsUploadSizeExceeded(err error) bool {
	return errors.As(err, &ErrUploadSizeExceeded{})
}
