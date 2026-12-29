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
	"context"
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// apiTokenContext reproduces the context an API token leaves behind by the time a
// request reaches a GroupService method: an organization and an authorization subject
// are set, but no user membership is, because WithCurrentMembershipsMiddleware returns
// early for API tokens. CurrentMembership(ctx) is therefore nil.
func apiTokenContext() context.Context {
	ctx := entities.WithCurrentOrg(context.Background(), &entities.Org{ID: uuid.NewString(), Name: "test-org"})
	subject := (&authz.SubjectAPIToken{ID: uuid.NewString()}).String()
	return usercontext.WithAuthzSubject(ctx, subject)
}

// TestGroupPermissionEndpointsWithAPIToken pins the fix for PFM-8780 and PFM-8778: an
// API token calling a group-membership endpoint must get a Forbidden error, not a
// nil-pointer panic. Both endpoints funnel through userHasPermissionOnGroupMembershipsWithPolicy,
// which used to dereference CurrentMembership(ctx).Resources without checking for nil.
//
// groupUseCase is intentionally nil: the permission check denies the API token before any
// group data is read, so the use case is never reached. If the guard regressed, these calls
// would panic instead of returning an error.
func TestGroupPermissionEndpointsWithAPIToken(t *testing.T) {
	groupID := uuid.NewString()
	groupRef := &pb.IdentityReference{Id: &groupID}

	testCases := []struct {
		name string
		call func(context.Context, *GroupService) error
	}{
		{
			// PFM-8780
			name: "ListPendingInvitations",
			call: func(ctx context.Context, g *GroupService) error {
				_, err := g.ListPendingInvitations(ctx, &pb.GroupServiceListPendingInvitationsRequest{GroupReference: groupRef})
				return err
			},
		},
		{
			// PFM-8778
			name: "ListMembers",
			call: func(ctx context.Context, g *GroupService) error {
				_, err := g.ListMembers(ctx, &pb.GroupServiceListMembersRequest{GroupReference: groupRef})
				return err
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			g := &GroupService{service: newTestService(t)}

			var err error
			require.NotPanics(t, func() {
				err = tc.call(apiTokenContext(), g)
			})
			require.Error(t, err)
			assert.True(t, kerrors.IsForbidden(err), "expected forbidden, got %v", err)
		})
	}
}

// TestUserHasPermissionOnGroupMembershipsWithPolicy covers the caller shapes the shared
// permission check resolves before it ever looks the group up, so groupUseCase stays nil.
func TestUserHasPermissionOnGroupMembershipsWithPolicy(t *testing.T) {
	orgID := uuid.NewString()
	groupID := uuid.NewString()
	groupRef := &pb.IdentityReference{Id: &groupID}

	testCases := []struct {
		name          string
		ctx           context.Context
		wantErr       bool
		wantForbidden bool
		wantNotFound  bool
	}{
		{
			// The reported crash: an API token has an authorization subject but no membership.
			name:          "api token without membership is forbidden, not a panic",
			ctx:           apiTokenContext(),
			wantErr:       true,
			wantForbidden: true,
		},
		{
			// An organization admin short-circuits before membership is read.
			name:    "organization admin is allowed",
			ctx:     usercontext.WithAuthzSubject(context.Background(), string(authz.RoleAdmin)),
			wantErr: false,
		},
		{
			// No authorization subject at all: the membership is reported as not found.
			name:         "no authorization subject is not found",
			ctx:          context.Background(),
			wantErr:      true,
			wantNotFound: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			g := &GroupService{service: newTestService(t)}

			var err error
			require.NotPanics(t, func() {
				err = g.userHasPermissionOnGroupMembershipsWithPolicy(tc.ctx, orgID, groupRef, authz.PolicyGroupListMemberships)
			})

			if !tc.wantErr {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			if tc.wantForbidden {
				assert.True(t, kerrors.IsForbidden(err), "expected forbidden, got %v", err)
			}
			if tc.wantNotFound {
				assert.True(t, kerrors.IsNotFound(err), "expected not found, got %v", err)
			}
		})
	}
}
