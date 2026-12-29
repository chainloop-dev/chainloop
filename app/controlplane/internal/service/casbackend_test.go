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
	"testing"
	"time"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	bizMocks "github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/mocks"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	backends "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/s3accesspoint"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

// TestBizCASBackendToPb_HidesManagedDetails guards the rule that
// managed-backend implementation details (AP ARN, provider ID) never
// leak to API clients. Non-managed rows keep their original Location
// and Provider; managed rows are rewritten to stable placeholders.
// Regression-prevention only — both fields are otherwise straightforward
// to map.
func TestBizCASBackendToPb_HidesManagedDetails(t *testing.T) {
	now := time.Now()
	realLocation := "arn:aws:s3:us-east-1:471112941097:accesspoint/chainloop-org-dev"
	realProvider := biz.CASBackendProvider("AWS-S3-ACCESS-POINT")

	realValidationError := "invalid credentials: location does not match access_point_arn \"" + realLocation + "\""

	base := biz.CASBackend{
		ID:          uuid.New(),
		Name:        "backend",
		Location:    realLocation,
		CreatedAt:   &now,
		UpdatedAt:   &now,
		ValidatedAt: &now,
		Provider:    realProvider,

		ValidationStatus: biz.CASBackendValidationFailed,
		ValidationError:  &realValidationError,
	}

	t.Run("non-managed exposes location and provider verbatim", func(t *testing.T) {
		in := base
		in.Managed = false
		got := bizCASBackendToPb(&in)
		assert.Equal(t, realLocation, got.Location,
			"non-managed rows must surface their real location")
		assert.Equal(t, string(realProvider), got.Provider,
			"non-managed rows must surface their real provider")
		assert.Equal(t, realValidationError, got.GetValidationError(),
			"non-managed rows must surface their real validation error")
		assert.False(t, got.IsManaged)
	})

	t.Run("managed replaces location and provider with placeholders", func(t *testing.T) {
		in := base
		in.Managed = true
		got := bizCASBackendToPb(&in)
		assert.Equal(t, biz.CASBackendManagedLocationDisplay, got.Location,
			"managed rows must never leak the underlying AP ARN")
		assert.Equal(t, biz.CASBackendManagedProviderDisplay, got.Provider,
			"managed rows must never leak the backing provider ID")
		assert.Equal(t, biz.CASBackendManagedValidationErrorDisplay, got.GetValidationError(),
			"managed rows must never leak the underlying validation error")
		assert.True(t, got.IsManaged)
	})

	t.Run("managed without a validation error reports none", func(t *testing.T) {
		in := base
		in.Managed = true
		in.ValidationError = nil
		assert.Nil(t, bizCASBackendToPb(&in).ValidationError)
	})
}

// TestCASBackendServiceUpdate_RejectsManaged checks that an update of a managed
// backend is refused before its credentials are validated. The validation error
// of the provider holds the real location, so it must not reach the client.
func TestCASBackendServiceUpdate_RejectsManaged(t *testing.T) {
	orgID := uuid.New()
	managed := &biz.CASBackend{
		ID: uuid.New(), Name: "managed", OrganizationID: orgID, Managed: true,
		Provider: s3accesspoint.ProviderID,
		Location: "arn:aws:s3:us-east-1:123456789012:accesspoint/chainloop-org-real",
	}

	repo := bizMocks.NewCASBackendRepo(t)
	repo.On("FindByNameInOrg", mock.Anything, orgID, managed.Name).Return(managed, nil)
	providers := backends.Providers{s3accesspoint.ProviderID: s3accesspoint.NewBackendProvider(nil)}
	uc, err := biz.NewCASBackendUseCase(repo, nil, providers, nil, nil, nil)
	require.NoError(t, err)

	// Well-formed credentials that point to another access point
	creds, err := structpb.NewStruct(map[string]any{
		"AccessPointARN": "arn:aws:s3:us-east-1:123456789012:accesspoint/other",
		"Region":         "us-east-1",
		"BaseRoleARN":    "arn:aws:iam::123456789012:role/other",
	})
	require.NoError(t, err)

	ctx := entities.WithCurrentOrg(t.Context(), &entities.Org{ID: orgID.String()})
	_, err = NewCASBackendService(uc, providers).Update(ctx, &pb.CASBackendServiceUpdateRequest{
		Name: managed.Name, Credentials: creds,
	})
	require.Error(t, err)
	assert.True(t, kerrors.IsBadRequest(err))
	assert.Contains(t, err.Error(), "managed CAS backends cannot be modified")
	assert.NotContains(t, err.Error(), managed.Location)
}

// TestIsManagedOnlyProvider locks down which provider IDs are reserved
// for the platform reconciler. If a new managed provider is added but
// this list isn't updated, users would be able to create the row
// directly via CASBackendService.Create — a privilege escalation against
// the managed-CAS trust model.
func TestIsManagedOnlyProvider(t *testing.T) {
	tests := []struct {
		id       string
		expected bool
	}{
		{s3accesspoint.ProviderID, true},
		{"AWS-S3", false},
		{"OCI", false},
		{"AzureBlob", false},
		{"INLINE", false},
		{"", false},
		{"unknown-provider", false},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			assert.Equal(t, tc.expected, isManagedOnlyProvider(tc.id))
		})
	}
}
