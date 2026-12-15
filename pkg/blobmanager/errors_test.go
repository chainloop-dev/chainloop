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

package backend

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	"github.com/stretchr/testify/assert"
)

// s3ResponseError returns the error that the AWS SDK returns for an S3 response with status code
func s3ResponseError(code int) error {
	return &smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: code}},
		Err:      &smithy.GenericAPIError{Code: http.StatusText(code)},
	}
}

func TestIsAccessDenied(t *testing.T) {
	testCases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil error", err: nil},
		{name: "plain error", err: errors.New("connection reset")},
		{name: "not found error", err: NewErrNotFound("artifact")},
		{name: "access denied error", err: NewErrAccessDenied(errors.New("boom")), want: true},
		{
			// HeadObject has no response body, so the SDK gives the status text as the error code
			name: "S3 HeadObject 403 response",
			err:  fmt.Errorf("reading from access point: %w", s3ResponseError(http.StatusForbidden)),
			want: true,
		},
		{name: "S3 500 response", err: s3ResponseError(http.StatusInternalServerError)},
		{
			name: "AWS AccessDenied error code",
			err:  fmt.Errorf("assuming role: %w", &smithy.GenericAPIError{Code: "AccessDenied", Message: "not authorized to perform sts:AssumeRole"}),
			want: true,
		},
		{name: "AWS NotFound error code", err: &smithy.GenericAPIError{Code: "NotFound"}},
		{
			name: "Azure 403 response",
			err:  fmt.Errorf("failed to get blob properties: %w", &azcore.ResponseError{StatusCode: http.StatusForbidden, ErrorCode: "AuthorizationPermissionMismatch"}),
			want: true,
		},
		{name: "Azure 404 response", err: &azcore.ResponseError{StatusCode: http.StatusNotFound}},
		{
			name: "OCI registry 403 response",
			err:  fmt.Errorf("getting image: %w", &transport.Error{StatusCode: http.StatusForbidden}),
			want: true,
		},
		{name: "OCI registry 401 response", err: &transport.Error{StatusCode: http.StatusUnauthorized}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsAccessDenied(tc.err))
		})
	}
}
