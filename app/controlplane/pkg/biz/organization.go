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

package biz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/auditor/events"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	config "github.com/chainloop-dev/chainloop/app/controlplane/pkg/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/chainloop-dev/chainloop/pkg/servicelogger"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
)

var organizationTracer = otelx.Tracer("chainloop-controlplane", "biz/organization")

type Organization struct {
	ID, Name  string
	CreatedAt *time.Time
	UpdatedAt *time.Time
	// BlockOnPolicyViolation blocks the workflow run if policy evaluation fails
	BlockOnPolicyViolation bool
	// PoliciesAllowedHostnames is an array of hostnames that are allowed to be used in the policies
	PoliciesAllowedHostnames []string
	// PreventImplicitWorkflowCreation prevents workflows and projects from being created implicitly during attestation init
	PreventImplicitWorkflowCreation bool
	// RestrictContractCreationToOrgAdmins restricts contract creation (org-level and project-level) to only organization admins
	RestrictContractCreationToOrgAdmins bool
	// APITokenInactivityThresholdDays is the number of days after which inactive API tokens are auto-revoked.
	// nil means the feature is disabled.
	APITokenInactivityThresholdDays *int
	// EnableAIAgentCollector enables automatic AI agent config collection during attestation init
	EnableAIAgentCollector bool
	// BlockAttestationsOnReleasedVersions rejects new attestations pushed to project versions that are already released (prerelease == false)
	BlockAttestationsOnReleasedVersions bool
	// SkipRunnerEnvVars opts out of storing the environment variables automatically discovered by the CI runner in the attestation
	SkipRunnerEnvVars bool
	// EnvVarRedaction replaces the values of selected env vars with a placeholder in new attestations. nil = no redaction
	EnvVarRedaction *EnvVarRedaction
	// PIIRedaction replaces personal data with a placeholder in new attestations: the known identity
	// env vars, the head commit author, and the PR/MR author and reviewer logins
	PIIRedaction bool
	// Suspended indicates whether the organization is suspended
	Suspended bool
}

// EnvVarRedaction is the org-level setting that redacts environment variable values in attestations.
type EnvVarRedaction struct {
	Mode envredaction.Mode `json:"mode"`
	// EnvVars holds the exact variable names, only for envredaction.ModeCustom
	EnvVars []string `json:"env_vars,omitempty"`
}

// Names returns the variable names that the setting redacts. A nil setting redacts nothing.
func (r *EnvVarRedaction) Names() ([]string, error) {
	if r == nil {
		return nil, nil
	}
	return envredaction.Names(r.Mode, r.EnvVars)
}

// RedactedEnvVars returns the names of the env vars that the organization redacts: the known
// identity variables when PII redaction is on, and the custom env var redaction list.
func (o *Organization) RedactedEnvVars() ([]string, error) {
	if o == nil {
		return nil, nil
	}

	names, err := o.EnvVarRedaction.Names()
	if err != nil {
		return nil, err
	}

	// Clone so that sorting does not change the stored setting
	names = slices.Clone(names)
	if o.PIIRedaction {
		names = append(names, runners.KnownIdentityEnvVars()...)
	}

	slices.Sort(names)
	return slices.Compact(names), nil
}

// normalize validates the setting and returns the value to store. Only the custom mode keeps
// the variable list, and an empty mode becomes ModeNone, which the repository clears.
func (r *EnvVarRedaction) normalize() (*EnvVarRedaction, error) {
	if _, err := r.Names(); err != nil {
		return nil, NewErrValidation(err)
	}

	switch r.Mode {
	case envredaction.ModeKnownIdentity:
		return &EnvVarRedaction{Mode: r.Mode}, nil
	case envredaction.ModeCustom:
		return &EnvVarRedaction{Mode: r.Mode, EnvVars: r.EnvVars}, nil
	default:
		return &EnvVarRedaction{Mode: envredaction.ModeNone}, nil
	}
}

// OrganizationUpdateOpts holds optional fields for updating an organization.
// Pointer fields use nil to indicate "no change". For PoliciesAllowedHostnames,
// nil means "no change" while an empty slice means "clear the list".
type OrganizationUpdateOpts struct {
	BlockOnPolicyViolation              *bool
	PoliciesAllowedHostnames            []string
	PreventImplicitWorkflowCreation     *bool
	RestrictContractCreationToOrgAdmins *bool
	APITokenInactivityThresholdDays     *int
	EnableAIAgentCollector              *bool
	BlockAttestationsOnReleasedVersions *bool
	SkipRunnerEnvVars                   *bool
	// EnvVarRedaction nil means no change. A value with envredaction.ModeNone clears the setting.
	EnvVarRedaction *EnvVarRedaction
	PIIRedaction    *bool
}

type OrganizationRepo interface {
	FindByID(ctx context.Context, orgID uuid.UUID) (*Organization, error)
	FindByName(ctx context.Context, name string) (*Organization, error)
	Create(ctx context.Context, name string) (*Organization, error)
	Update(ctx context.Context, id uuid.UUID, opts *OrganizationUpdateOpts) (*Organization, error)
	Delete(ctx context.Context, ID uuid.UUID) error
	// FindWithTokenInactivityThreshold returns orgs that have api_token_inactivity_threshold_days set (non-nil).
	FindWithTokenInactivityThreshold(ctx context.Context) ([]*Organization, error)
	SetSuspended(ctx context.Context, id uuid.UUID, suspended bool) error
}

type OrganizationUseCase struct {
	orgRepo           OrganizationRepo
	logger            *log.Helper
	casBackendUseCase *CASBackendUseCase
	integrationUC     *IntegrationUseCase
	membershipRepo    MembershipRepo
	onboardingConfig  []*config.OnboardingSpec
	auditor           *AuditorUseCase
}

func NewOrganizationUseCase(repo OrganizationRepo, repoUC *CASBackendUseCase, auditor *AuditorUseCase, iUC *IntegrationUseCase, mRepo MembershipRepo, onboardingConfig []*config.OnboardingSpec, l log.Logger) *OrganizationUseCase {
	if l == nil {
		l = log.NewStdLogger(io.Discard)
	}

	uc := &OrganizationUseCase{orgRepo: repo,
		logger:            servicelogger.ScopedHelper(l, "biz/organization"),
		casBackendUseCase: repoUC,
		integrationUC:     iUC,
		membershipRepo:    mRepo,
		onboardingConfig:  onboardingConfig,
		auditor:           auditor,
	}

	if len(onboardingConfig) > 0 {
		for _, spec := range onboardingConfig {
			uc.logger.Infow("msg", "Auto-onboarding enabled", "org", spec.GetName(), "role", spec.GetRole())
		}
	}

	return uc
}

const RandomNameMaxTries = 10

var reservedOrgNames = []string{"admin", "default"}

type createOptions struct {
	createInlineBackend bool
}

type CreateOpt func(*createOptions)

// Optionally create an inline CAS-backend
func WithCreateInlineBackend() CreateOpt {
	return func(o *createOptions) {
		o.createInlineBackend = true
	}
}

func (uc *OrganizationUseCase) CreateWithRandomName(ctx context.Context, opts ...CreateOpt) (*Organization, error) {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.CreateWithRandomName")
	defer span.End()

	// Try 10 times to create a random name
	for i := 0; i < RandomNameMaxTries; i++ {
		// Create a random name using a short unique prefix
		prefix := "org-" + uuid.NewString()[:8]
		name, err := generateValidDNS1123WithSuffix(prefix)
		if err != nil {
			return nil, fmt.Errorf("failed to generate random name: %w", err)
		}

		org, err := uc.doCreate(ctx, name, opts...)
		if err != nil {
			// We retry if the organization already exists
			if IsErrAlreadyExists(err) {
				uc.logger.Debugw("msg", "Org exists!", "name", name)
				continue
			}
			return nil, err
		}

		return org, nil
	}

	return nil, errors.New("failed to create a random organization name")
}

// Create an organization with the given name
func (uc *OrganizationUseCase) Create(ctx context.Context, name string, opts ...CreateOpt) (*Organization, error) {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.Create")
	defer span.End()

	org, err := uc.doCreate(ctx, name, opts...)
	if err != nil {
		if IsErrAlreadyExists(err) {
			return nil, NewErrAlreadyExistsStr("organization already exists")
		}

		return nil, fmt.Errorf("failed to create organization: %w", err)
	}

	return org, nil
}

var errOrgName = errors.New("org names must only contain lowercase letters, numbers, or hyphens. Examples of valid org names are \"myorg\", \"myorg-123\"")

func (uc *OrganizationUseCase) doCreate(ctx context.Context, name string, opts ...CreateOpt) (*Organization, error) {
	uc.logger.Infow("msg", "Creating organization", "name", name)

	// Check if the name is in the list of protected names
	for _, protected := range reservedOrgNames {
		if name == protected {
			return nil, NewErrValidation(fmt.Errorf("organization name '%s' is reserved and cannot be used", name))
		}
	}

	if err := ValidateIsDNS1123(name); err != nil {
		return nil, NewErrValidation(errOrgName)
	}

	options := &createOptions{}
	for _, o := range opts {
		o(options)
	}

	org, err := uc.orgRepo.Create(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("failed to create organization: %w", err)
	}

	if options.createInlineBackend {
		// Create inline CAS-backend
		if _, err := uc.casBackendUseCase.CreateInlineBackend(ctx, org.ID); err != nil {
			return nil, fmt.Errorf("failed to create inline backend: %w", err)
		}
	}

	orgUUID, err := uuid.Parse(org.ID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	uc.auditor.Dispatch(ctx, &events.OrgCreated{
		OrgBase: &events.OrgBase{OrgID: &orgUUID, OrgName: org.Name}}, &orgUUID,
	)

	return org, nil
}

func (uc *OrganizationUseCase) Update(ctx context.Context, userID, orgName string, opts *OrganizationUpdateOpts) (*Organization, error) {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.Update")
	defer span.End()

	if opts == nil {
		opts = &OrganizationUpdateOpts{}
	}

	if opts.EnvVarRedaction != nil {
		normalized, err := opts.EnvVarRedaction.normalize()
		if err != nil {
			return nil, err
		}
		// Copy so the caller's opts are not changed
		o := *opts
		o.EnvVarRedaction = normalized

		// The known identity mode is deprecated: PII redaction includes its variables.
		// Older clients still send it, so it turns PII redaction on and clears the env var setting.
		if normalized.Mode == envredaction.ModeKnownIdentity {
			if o.PIIRedaction != nil && !*o.PIIRedaction {
				return nil, NewErrValidationStr("the known identity env var redaction mode requires PII redaction, which is turned off in the same request")
			}
			o.PIIRedaction = ToPtr(true)
			o.EnvVarRedaction = &EnvVarRedaction{Mode: envredaction.ModeNone}
		}
		opts = &o
	}

	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	// Make sure that the organization exists and that the user is a member of it
	membership, err := uc.membershipRepo.FindByOrgNameAndUser(ctx, orgName, userUUID)
	if err != nil {
		return nil, fmt.Errorf("failed to find memberships: %w", err)
	} else if membership == nil {
		return nil, NewErrNotFound("membership")
	}

	// These settings are organization-wide security controls, so they require an
	// admin membership in the organization being updated. Authorizing against this
	// membership, and not against the caller's current role, is what keeps a user
	// from tampering with another organization they happen to belong to.
	if !membership.Role.IsAdmin() {
		return nil, NewErrUnauthorizedStr("only organization admins can update the organization settings")
	}

	orgUUID, err := uuid.Parse(membership.Org.ID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	// Perform the update
	org, err := uc.orgRepo.Update(ctx, orgUUID, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to update organization: %w", err)
	} else if org == nil {
		return nil, NewErrNotFound("organization")
	}

	return org, nil
}

func (uc *OrganizationUseCase) FindByID(ctx context.Context, id string) (*Organization, error) {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.FindByID")
	defer span.End()

	orgUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	org, err := uc.orgRepo.FindByID(ctx, orgUUID)
	if err != nil {
		return nil, fmt.Errorf("failed to find organization: %w", err)
	} else if org == nil {
		return nil, NewErrNotFound("organization")
	}

	return org, nil
}

func (uc *OrganizationUseCase) FindByName(ctx context.Context, name string) (*Organization, error) {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.FindByName")
	defer span.End()

	org, err := uc.orgRepo.FindByName(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("failed to find organization: %w", err)
	} else if org == nil {
		return nil, NewErrNotFound("organization")
	}

	return org, nil
}

// Delete soft-deletes an organization and all relevant data
func (uc *OrganizationUseCase) Delete(ctx context.Context, id string) error {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.Delete")
	defer span.End()

	orgUUID, err := uuid.Parse(id)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	org, err := uc.orgRepo.FindByID(ctx, orgUUID)
	if err != nil {
		return err
	} else if org == nil {
		return NewErrNotFound("organization")
	}

	// Delete all memberships for this organization
	// Memberships should be removed when an organization is soft-deleted
	// since they represent access rights that should be revoked
	memberships, _, err := uc.membershipRepo.FindByOrg(ctx, orgUUID, nil, nil)
	if err != nil {
		return fmt.Errorf("failed to find memberships: %w", err)
	}

	for _, m := range memberships {
		if err := uc.membershipRepo.Delete(ctx, m.ID); err != nil {
			return fmt.Errorf("failed to delete membership: %w", err)
		}
	}

	// Soft-delete the organization
	return uc.orgRepo.Delete(ctx, orgUUID)
}

// AutoOnboardOrganizations creates the organizations specified in the onboarding config and assigns the user to them
// with the specified role if they are not already a member.
func (uc *OrganizationUseCase) AutoOnboardOrganizations(ctx context.Context, userID string) error {
	ctx, span := otelx.Start(ctx, organizationTracer, "OrganizationUseCase.AutoOnboardOrganizations")
	defer span.End()

	// Parse user UUID
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	for _, spec := range uc.onboardingConfig {
		// Find organization or skip onboarding if it doesn't exist
		org, err := uc.orgRepo.FindByName(ctx, spec.GetName())
		if err != nil {
			return fmt.Errorf("failed to find organization: %w", err)
		} else if org == nil {
			uc.logger.Infow("msg", "can't auto-onboard to organization, not found", "name", spec.GetName())
			continue
		}

		// Ensure user membership
		if err := uc.ensureUserMembership(ctx, org, userUUID, PbRoleToBiz(spec.GetRole())); err != nil {
			return fmt.Errorf("failed to ensure user membership: %w", err)
		}
	}

	return nil
}

// ensureUserMembership ensures that a user is a member of the specified organization with the appropriate role.
// If the membership does not exist, it creates it.
func (uc *OrganizationUseCase) ensureUserMembership(ctx context.Context, org *Organization, userUUID uuid.UUID, role authz.Role) error {
	orgUUID, err := uuid.Parse(org.ID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	m, err := uc.membershipRepo.FindByOrgAndUser(ctx, orgUUID, userUUID)
	if err != nil {
		return fmt.Errorf("failed to find membership: %w", err)
	}

	if m != nil {
		// Membership already exists, no further action needed
		return nil
	}

	// Create the membership with the specified role
	_, err = uc.membershipRepo.Create(ctx, orgUUID, userUUID, true, role)
	if err != nil {
		return fmt.Errorf("failed to create membership: %w", err)
	}

	uc.logger.Infow("msg", "User auto-onboarded to organization", "orgName", org.Name, "orgID", orgUUID, "user", userUUID, "role", role)
	return nil
}
