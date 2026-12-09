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
	"io"
	"testing"
	"time"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/mocks"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// TestUpdateIsPinnedToCurrentOrg is a regression test for CP-N1. The authz
// middleware evaluates the caller's role against the organization selected in
// the request headers, so Update must refuse to operate on any other
// organization. Otherwise an admin of org A could target org B by naming it in
// the request body.
func TestUpdateIsPinnedToCurrentOrg(t *testing.T) {
	// A nil use case is deliberate: a request that reaches the biz layer means
	// the guard did not run, and the test fails loudly instead of silently
	// passing.
	svc := NewOrganizationService(nil, nil)

	ctxWithOrg := func(orgName string) context.Context {
		ctx := entities.WithCurrentUser(context.Background(), &entities.User{ID: uuid.NewString(), Email: "user@test.com"})
		return entities.WithCurrentOrg(ctx, &entities.Org{ID: uuid.NewString(), Name: orgName})
	}

	testCases := []struct {
		name       string
		currentOrg string
		reqName    string
	}{
		{name: "different organization", currentOrg: "my-org", reqName: "victim-org"},
		{name: "empty name", currentOrg: "my-org", reqName: ""},
		{name: "case variation", currentOrg: "my-org", reqName: "My-Org"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.Update(ctxWithOrg(tc.currentOrg), &pb.OrganizationServiceUpdateRequest{
				Name:                   tc.reqName,
				BlockOnPolicyViolation: toPtrBool(false),
			})

			require.Error(t, err)
			assert.Nil(t, got)
			assert.True(t, errors.IsForbidden(err), "want forbidden, got %v", err)
		})
	}
}

// membershipRepoStub returns the membership for the selected organization.
type membershipRepoStub struct {
	biz.MembershipRepo
	membership *biz.Membership
}

func (m *membershipRepoStub) FindByOrgAndUser(_ context.Context, orgID, _ uuid.UUID) (*biz.Membership, error) {
	if m.membership.Org.ID != orgID.String() {
		return nil, nil
	}
	return m.membership, nil
}

// TestUpdateRenameRequiresOwner checks that only an org owner can rename the organization (R-001).
// An admin who is not an owner gets a permission error, and the request changes no setting.
// The same admin can still update the other settings.
func TestUpdateRenameRequiresOwner(t *testing.T) {
	logger := log.NewStdLogger(io.Discard)
	enforcer, err := authz.NewCasbinEnforcer(&authz.Config{RolesMap: authz.RolesMap})
	require.NoError(t, err)
	authzUC := biz.NewAuthzUseCase(&biz.AuthzUseCaseConfig{CasbinEnforcer: enforcer, Logger: logger})

	orgID := uuid.New()
	now := time.Now()
	org := &biz.Organization{ID: orgID.String(), Name: "my-org", CreatedAt: &now, UpdatedAt: &now}

	ctxWithRole := func(role authz.Role) context.Context {
		ctx := entities.WithCurrentUser(context.Background(), &entities.User{ID: uuid.NewString(), Email: "user@test.com"})
		ctx = entities.WithCurrentOrg(ctx, &entities.Org{ID: org.ID, Name: org.Name})
		ctx = usercontext.WithAuthzSubject(ctx, string(role))

		return entities.WithMembership(ctx, &entities.Membership{Resources: []*entities.ResourceMembership{
			{ResourceType: authz.ResourceTypeOrganization, ResourceID: orgID, Role: role},
		}})
	}

	newSvc := func(t *testing.T, role authz.Role) (*OrganizationService, *mocks.OrganizationRepo) {
		repo := mocks.NewOrganizationRepo(t)
		mRepo := &membershipRepoStub{membership: &biz.Membership{Org: org, Role: role}}
		orgUC := biz.NewOrganizationUseCase(repo, nil, biz.NewAuditorUseCase(nil, logger), nil, mRepo, nil, logger)

		return NewOrganizationService(nil, orgUC, WithEnforcer(authzUC), WithLogger(logger)), repo
	}

	t.Run("an admin who is not an owner cannot rename", func(t *testing.T) {
		// The repository mock has no expectations, so a call to Update fails the test
		svc, _ := newSvc(t, authz.RoleAdmin)

		got, err := svc.Update(ctxWithRole(authz.RoleAdmin), &pb.OrganizationServiceUpdateRequest{
			Name:                   org.Name,
			NewName:                biz.ToPtr("new-name"),
			BlockOnPolicyViolation: toPtrBool(true),
		})
		require.Error(t, err)
		assert.Nil(t, got)
		assert.True(t, errors.IsForbidden(err), "want forbidden, got %v", err)
	})

	t.Run("the same admin can update the other settings", func(t *testing.T) {
		svc, repo := newSvc(t, authz.RoleAdmin)
		repo.On("Update", mock.Anything, orgID, mock.MatchedBy(func(o *biz.OrganizationUpdateOpts) bool {
			return o.NewName == nil && o.BlockOnPolicyViolation != nil && *o.BlockOnPolicyViolation
		})).Return(&biz.Organization{ID: org.ID, Name: org.Name, CreatedAt: &now, UpdatedAt: &now, BlockOnPolicyViolation: true}, "", nil).Once()

		got, err := svc.Update(ctxWithRole(authz.RoleAdmin), &pb.OrganizationServiceUpdateRequest{
			Name:                   org.Name,
			BlockOnPolicyViolation: toPtrBool(true),
		})
		require.NoError(t, err)
		assert.Equal(t, pb.OrgItem_POLICY_VIOLATION_BLOCKING_STRATEGY_BLOCK, got.Result.DefaultPolicyViolationStrategy)
	})

	t.Run("a stale owner role in the request cannot override the stored membership", func(t *testing.T) {
		svc, _ := newSvc(t, authz.RoleAdmin)

		got, err := svc.Update(ctxWithRole(authz.RoleOwner), &pb.OrganizationServiceUpdateRequest{
			Name:    org.Name,
			NewName: biz.ToPtr("new-name"),
		})
		require.Error(t, err)
		assert.Nil(t, got)
		assert.True(t, errors.IsForbidden(err), "want forbidden, got %v", err)
	})

	t.Run("an owner can rename", func(t *testing.T) {
		svc, repo := newSvc(t, authz.RoleOwner)
		repo.On("Update", mock.Anything, orgID, mock.MatchedBy(func(o *biz.OrganizationUpdateOpts) bool {
			return o.NewName != nil && *o.NewName == "new-name"
		})).Return(&biz.Organization{ID: org.ID, Name: "new-name", CreatedAt: &now, UpdatedAt: &now}, org.Name, nil).Once()

		got, err := svc.Update(ctxWithRole(authz.RoleOwner), &pb.OrganizationServiceUpdateRequest{
			Name:    org.Name,
			NewName: biz.ToPtr("new-name"),
		})
		require.NoError(t, err)
		assert.Equal(t, "new-name", got.Result.Name)
	})
}

func toPtrBool(b bool) *bool {
	return &b
}
