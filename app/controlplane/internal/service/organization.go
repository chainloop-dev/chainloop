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
	"context"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	errors "github.com/go-kratos/kratos/v2/errors"

	"github.com/google/uuid"
)

type OrganizationService struct {
	pb.UnimplementedOrganizationServiceServer
	*service

	membershipUC *biz.MembershipUseCase
	orgUC        *biz.OrganizationUseCase
}

func NewOrganizationService(muc *biz.MembershipUseCase, ouc *biz.OrganizationUseCase, opts ...NewOpt) *OrganizationService {
	return &OrganizationService{
		service:      newService(opts...),
		membershipUC: muc,
		orgUC:        ouc,
	}
}

// Create persists an organization with a given name and associates it with the current user.
func (s *OrganizationService) Create(ctx context.Context, req *pb.OrganizationServiceCreateRequest) (*pb.OrganizationServiceCreateResponse, error) {
	currentUser, _, err := requireCurrentUserOrAPIToken(ctx)
	if err != nil {
		return nil, err
	}

	canCreate, err := s.canCreateOrganization(ctx)
	if err != nil {
		return nil, err
	}

	if !canCreate {
		return nil, errors.Forbidden("forbidden", "creation of organizations is restricted to instance admins")
	}

	// Create an organization with an associated inline CAS backend
	org, err := s.orgUC.Create(ctx, req.Name, biz.WithCreateInlineBackend())
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	// Add membership if invoker is a user
	if currentUser != nil {
		if _, err := s.membershipUC.Create(ctx, org.ID, currentUser.ID, biz.WithMembershipRole(authz.RoleOwner), biz.WithCurrentMembership()); err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}
	}

	return &pb.OrganizationServiceCreateResponse{Result: bizOrgToPb(org)}, nil
}

func (s *OrganizationService) Update(ctx context.Context, req *pb.OrganizationServiceUpdateRequest) (*pb.OrganizationServiceUpdateResponse, error) {
	currentUser, err := requireCurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	currentOrg, err := requireCurrentOrg(ctx)
	if err != nil {
		return nil, err
	}

	// The authorization middleware evaluates the caller's role against the organization
	// selected in the request headers, so the update has to target that same organization.
	// Honoring an arbitrary name here would let an admin of one organization change the
	// settings of another one they merely belong to.
	if req.Name != currentOrg.Name {
		return nil, errors.Forbidden("forbidden", "the organization to update must be the currently selected one")
	}

	// A rename affects the organization as much as its deletion, so only owners can do it.
	// Force RBAC so that the admin role does not skip the check.
	if req.NewName != nil {
		orgUUID, err := uuid.Parse(currentOrg.ID)
		if err != nil {
			return nil, handleUseCaseErr(ctx, biz.NewErrInvalidUUID(err), s.log)
		}

		if err := s.authorizeResource(ctx, authz.PolicyOrganizationRename, authz.ResourceTypeOrganization, orgUUID, withForceRBAC()); err != nil {
			return nil, errors.Forbidden("forbidden", "only organization owners can rename the organization")
		}
	}

	// we want to differentiate between setting the value to empty or not setting it at all
	// to do that we will use a nil slice to represent not setting it at all
	var policiesAllowedHostnames []string
	if req.UpdatePoliciesAllowedHostnames {
		policiesAllowedHostnames = req.PoliciesAllowedHostnames
		// explicitly set the slice so we can differentiate between an empty slice and a nil slice
		if len(policiesAllowedHostnames) == 0 {
			policiesAllowedHostnames = []string{}
		}
	}

	var apiTokenMaxDaysInactive *int
	if req.ApiTokenMaxDaysInactive != nil {
		days := int(req.GetApiTokenMaxDaysInactive())
		if days < 0 || days > 365 {
			return nil, errors.BadRequest("invalid", "api_token_max_days_inactive must be between 0 and 365")
		}
		apiTokenMaxDaysInactive = &days
	}

	org, err := s.orgUC.Update(ctx, currentUser.ID, currentOrg.Name, &biz.OrganizationUpdateOpts{
		BlockOnPolicyViolation:              req.BlockOnPolicyViolation,
		PoliciesAllowedHostnames:            policiesAllowedHostnames,
		PreventImplicitWorkflowCreation:     req.PreventImplicitWorkflowCreation,
		RestrictContractCreationToOrgAdmins: req.RestrictContractCreationToOrgAdmins,
		APITokenInactivityThresholdDays:     apiTokenMaxDaysInactive,
		EnableAIAgentCollector:              req.EnableAiAgentCollector,
		BlockAttestationsOnReleasedVersions: req.BlockAttestationsOnReleasedVersions,
		SkipRunnerEnvVars:                   req.SkipRunnerEnvVars,
		EnvVarRedaction:                     pbEnvVarRedactionToBiz(req.EnvVarRedaction),
		NewName:                             req.NewName,
	})
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &pb.OrganizationServiceUpdateResponse{Result: bizOrgToPb(org)}, nil
}

// pbEnvVarRedactionToBiz converts the API setting. nil means "not set"; TYPE_UNSPECIFIED means no redaction.
// An unknown type becomes an invalid mode, so the use case rejects it and does not clear the stored setting.
// The use case validates the setting and keeps the names only for the custom mode.
func pbEnvVarRedactionToBiz(r *pb.EnvVarRedaction) *biz.EnvVarRedaction {
	if r == nil {
		return nil
	}

	var mode envredaction.Mode
	switch r.GetType() {
	case pb.EnvVarRedaction_TYPE_UNSPECIFIED:
		mode = envredaction.ModeNone
	case pb.EnvVarRedaction_TYPE_KNOWN_IDENTITY:
		mode = envredaction.ModeKnownIdentity
	case pb.EnvVarRedaction_TYPE_CUSTOM:
		mode = envredaction.ModeCustom
	default:
		mode = envredaction.Mode(r.GetType().String())
	}

	return &biz.EnvVarRedaction{Mode: mode, EnvVars: r.GetEnvVars()}
}

// bizEnvVarRedactionToPb converts the stored setting. nil (no redaction) stays nil.
// The use case keeps EnvVars only for the custom mode.
func bizEnvVarRedactionToPb(r *biz.EnvVarRedaction) *pb.EnvVarRedaction {
	if r == nil {
		return nil
	}

	out := &pb.EnvVarRedaction{Type: pb.EnvVarRedaction_TYPE_UNSPECIFIED, EnvVars: r.EnvVars}
	switch r.Mode {
	case envredaction.ModeKnownIdentity:
		out.Type = pb.EnvVarRedaction_TYPE_KNOWN_IDENTITY
	case envredaction.ModeCustom:
		out.Type = pb.EnvVarRedaction_TYPE_CUSTOM
	}

	return out
}

func (s *OrganizationService) Delete(ctx context.Context, req *pb.OrganizationServiceDeleteRequest) (*pb.OrganizationServiceDeleteResponse, error) {
	if _, err := requireCurrentUser(ctx); err != nil {
		return nil, err
	}

	// Find the organization to get its UUID for authorization
	org, err := s.orgUC.FindByName(ctx, req.Name)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	orgUUID, err := uuid.Parse(org.ID)
	if err != nil {
		return nil, handleUseCaseErr(ctx, biz.NewErrInvalidUUID(err), s.log)
	}

	// Check if user has permission to delete this specific organization
	// Force RBAC to ensure only owners can delete, even if they have admin privileges elsewhere
	if err := s.authorizeResource(ctx, authz.PolicyOrganizationDelete, authz.ResourceTypeOrganization, orgUUID, withForceRBAC()); err != nil {
		return nil, errors.Forbidden("forbidden", "only organization owners can delete the organization")
	}

	if err := s.orgUC.Delete(ctx, orgUUID.String()); err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &pb.OrganizationServiceDeleteResponse{}, nil
}

func (s *OrganizationService) ListMemberships(ctx context.Context, req *pb.OrganizationServiceListMembershipsRequest) (*pb.OrganizationServiceListMembershipsResponse, error) {
	currentOrg, err := requireCurrentOrg(ctx)
	if err != nil {
		return nil, err
	}

	// Initialize the pagination options, with default values
	paginationOpts, err := initializePaginationOpts(req.GetPagination())
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	opts := &biz.ListByOrgOpts{
		Name:  req.Name,
		Email: req.Email,
	}

	if req.MembershipId != nil {
		membershipUUID, err := uuid.Parse(req.GetMembershipId())
		if err != nil {
			return nil, handleUseCaseErr(ctx, err, s.log)
		}

		opts.MembershipID = &membershipUUID
	}

	if req.Role != nil {
		castedRole := biz.PbRoleToBiz(req.GetRole())
		opts.Role = &castedRole
	}

	memberships, count, err := s.membershipUC.ByOrg(ctx, currentOrg.ID, opts, paginationOpts)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	result := make([]*pb.OrgMembershipItem, 0, len(memberships))
	for _, m := range memberships {
		result = append(result, bizMembershipToPb(m))
	}

	return &pb.OrganizationServiceListMembershipsResponse{
		Result:     result,
		Pagination: paginationToPb(count, paginationOpts.Offset(), paginationOpts.Limit()),
	}, nil
}

func (s *OrganizationService) DeleteMembership(ctx context.Context, req *pb.OrganizationServiceDeleteMembershipRequest) (*pb.OrganizationServiceDeleteMembershipResponse, error) {
	currentOrg, err := requireCurrentOrg(ctx)
	if err != nil {
		return nil, err
	}

	currentUser, err := requireCurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	callerRole := authz.Role(usercontext.CurrentAuthzSubject(ctx))
	if err := s.membershipUC.DeleteOther(ctx, currentOrg.ID, currentUser.ID, req.MembershipId, callerRole); err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &pb.OrganizationServiceDeleteMembershipResponse{}, nil
}

func (s *OrganizationService) UpdateMembership(ctx context.Context, req *pb.OrganizationServiceUpdateMembershipRequest) (*pb.OrganizationServiceUpdateMembershipResponse, error) {
	currentOrg, err := requireCurrentOrg(ctx)
	if err != nil {
		return nil, err
	}

	currentUser, err := requireCurrentUser(ctx)
	if err != nil {
		return nil, err
	}

	callerRole := authz.Role(usercontext.CurrentAuthzSubject(ctx))
	m, err := s.membershipUC.UpdateRole(ctx, currentOrg.ID, currentUser.ID, req.MembershipId, biz.PbRoleToBiz(req.Role), callerRole)
	if err != nil {
		return nil, handleUseCaseErr(ctx, err, s.log)
	}

	return &pb.OrganizationServiceUpdateMembershipResponse{Result: bizMembershipToPb(m)}, nil
}

func (s *OrganizationService) canCreateOrganization(ctx context.Context) (bool, error) {
	// if org creation restriction is disabled, allow creation to all users
	if !s.authz.RestrictOrgCreation && entities.CurrentUser(ctx) != nil {
		return true, nil
	}

	// otherwise, check for permissions (both users and API tokens)
	if err := s.checkPolicy(ctx, authz.PolicyOrganizationCreate); err != nil {
		return false, err
	}

	return true, nil
}
