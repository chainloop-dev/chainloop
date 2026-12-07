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

package data

import (
	"context"
	"fmt"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/organization"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
)

var organizationRepoTracer = otelx.Tracer("chainloop-controlplane", "data/organization")

type OrganizationRepo struct {
	data *Data
	log  *log.Helper
}

func NewOrganizationRepo(data *Data, logger log.Logger) biz.OrganizationRepo {
	return &OrganizationRepo{
		data: data,
		log:  log.NewHelper(logger),
	}
}

func (r *OrganizationRepo) Create(ctx context.Context, name string) (*biz.Organization, error) {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.Create")
	defer span.End()

	org, err := r.data.DB.Organization.Create().
		SetName(name).
		Save(ctx)
	if err != nil && ent.IsConstraintError(err) {
		return nil, biz.NewErrAlreadyExists(err)
	} else if err != nil {
		return nil, err
	}

	// Reloading the organization to get the proper created_at field from the DB
	// Otherwise there is a mismatch between the created_at field in the DB (millisecods) and the one in the struct (nanoseconds)
	return r.FindByID(ctx, org.ID)
}

func (r *OrganizationRepo) FindByID(ctx context.Context, id uuid.UUID) (*biz.Organization, error) {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.FindByID")
	defer span.End()

	org, err := r.data.DB.Organization.Query().Where(organization.ID(id), organization.DeletedAtIsNil()).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	} else if org == nil {
		return nil, nil
	}

	return entOrgToBizOrg(org), nil
}

// FindByName finds an organization by name.
func (r *OrganizationRepo) FindByName(ctx context.Context, name string) (*biz.Organization, error) {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.FindByName")
	defer span.End()

	org, err := r.data.DB.Organization.Query().Where(organization.NameEQ(name), organization.DeletedAtIsNil()).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	} else if org == nil {
		return nil, nil
	}

	return entOrgToBizOrg(org), nil
}

// Update applies the update. When updateOpts.NewName is set, it runs in a transaction that first
// locks the organization row and reads its name under the lock, so that two renames of the same
// organization run one after the other. It returns the old name only when the name changes.
func (r *OrganizationRepo) Update(ctx context.Context, id uuid.UUID, updateOpts *biz.OrganizationUpdateOpts) (*biz.Organization, string, error) {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.Update")
	defer span.End()

	if updateOpts == nil {
		updateOpts = &biz.OrganizationUpdateOpts{}
	}

	var (
		oldName string
		saved   *ent.Organization
		err     error
	)
	if updateOpts.NewName == nil {
		saved, err = saveOrgUpdate(ctx, r.data.DB, id, updateOpts, "")
	} else {
		err = WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
			current, err := tx.Organization.Query().
				Where(organization.ID(id), organization.DeletedAtIsNil()).
				Select(organization.FieldName).
				ForUpdate().
				Only(ctx)
			if err != nil {
				return fmt.Errorf("locking the organization: %w", err)
			}

			newName := ""
			if current.Name != *updateOpts.NewName {
				oldName, newName = current.Name, *updateOpts.NewName
			}

			// Return the row that this transaction wrote, not a later read that a second rename can change
			saved, err = saveOrgUpdate(ctx, tx.Client(), id, updateOpts, newName)
			return err
		})
	}
	if err != nil {
		return nil, "", err
	}

	return entOrgToBizOrg(saved), oldName, nil
}

// saveOrgUpdate writes the settings of updateOpts, and the name when newName is not empty.
// It returns the updated row.
func saveOrgUpdate(ctx context.Context, client *ent.Client, id uuid.UUID, updateOpts *biz.OrganizationUpdateOpts, newName string) (*ent.Organization, error) {
	query := client.Organization.UpdateOneID(id).
		Where(organization.DeletedAtIsNil()).
		SetNillableBlockOnPolicyViolation(updateOpts.BlockOnPolicyViolation).
		SetNillablePreventImplicitWorkflowCreation(updateOpts.PreventImplicitWorkflowCreation).
		SetNillableRestrictContractCreationToOrgAdmins(updateOpts.RestrictContractCreationToOrgAdmins).
		SetNillableEnableAiAgentCollector(updateOpts.EnableAIAgentCollector).
		SetNillableBlockAttestationsOnReleasedVersions(updateOpts.BlockAttestationsOnReleasedVersions).
		SetNillableSkipRunnerEnvVars(updateOpts.SkipRunnerEnvVars).
		SetUpdatedAt(time.Now())

	if newName != "" {
		query.SetName(newName)
	}

	if updateOpts.PoliciesAllowedHostnames != nil {
		query.SetPoliciesAllowedHostnames(updateOpts.PoliciesAllowedHostnames)
	}

	if r := updateOpts.EnvVarRedaction; r != nil {
		if r.Mode == envredaction.ModeNone {
			query.ClearEnvVarRedaction()
		} else {
			query.SetEnvVarRedaction(r)
		}
	}

	if updateOpts.APITokenInactivityThresholdDays != nil {
		if *updateOpts.APITokenInactivityThresholdDays == 0 {
			query.ClearAPITokenInactivityThresholdDays()
		} else {
			query.SetAPITokenInactivityThresholdDays(*updateOpts.APITokenInactivityThresholdDays)
		}
	}

	org, err := query.Save(ctx)
	if err != nil {
		// The unique index on the name rejects a name that another organization uses
		if ent.IsConstraintError(err) {
			return nil, biz.NewErrAlreadyExists(err)
		}

		return nil, fmt.Errorf("failed to update organization: %w", err)
	}

	return org, nil
}

// FindWithTokenInactivityThreshold returns organizations that have the api_token_inactivity_threshold_days set.
func (r *OrganizationRepo) FindWithTokenInactivityThreshold(ctx context.Context) ([]*biz.Organization, error) {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.FindWithTokenInactivityThreshold")
	defer span.End()

	orgs, err := r.data.DB.Organization.Query().
		Where(
			organization.APITokenInactivityThresholdDaysNotNil(),
			organization.DeletedAtIsNil(),
		).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to query organizations with token inactivity threshold: %w", err)
	}

	result := make([]*biz.Organization, 0, len(orgs))
	for _, org := range orgs {
		result = append(result, entOrgToBizOrg(org))
	}

	return result, nil
}

// Delete soft-deletes an organization by ID.
func (r *OrganizationRepo) Delete(ctx context.Context, id uuid.UUID) error {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.Delete")
	defer span.End()

	return r.data.DB.Organization.UpdateOneID(id).
		Where(organization.DeletedAtIsNil()).
		SetDeletedAt(time.Now()).
		SetUpdatedAt(time.Now()).
		Exec(ctx)
}

// SetSuspended sets or clears the suspended flag on an organization.
func (r *OrganizationRepo) SetSuspended(ctx context.Context, id uuid.UUID, suspended bool) error {
	ctx, span := otelx.Start(ctx, organizationRepoTracer, "OrganizationRepo.SetSuspended")
	defer span.End()

	return r.data.DB.Organization.UpdateOneID(id).
		Where(organization.DeletedAtIsNil()).
		SetSuspended(suspended).
		SetUpdatedAt(time.Now()).
		Exec(ctx)
}

func entOrgToBizOrg(eu *ent.Organization) *biz.Organization {
	return &biz.Organization{
		Name: eu.Name, ID: eu.ID.String(),
		CreatedAt:                           toTimePtr(eu.CreatedAt),
		UpdatedAt:                           toTimePtr(eu.UpdatedAt),
		BlockOnPolicyViolation:              eu.BlockOnPolicyViolation,
		PoliciesAllowedHostnames:            eu.PoliciesAllowedHostnames,
		PreventImplicitWorkflowCreation:     eu.PreventImplicitWorkflowCreation,
		RestrictContractCreationToOrgAdmins: eu.RestrictContractCreationToOrgAdmins,
		APITokenInactivityThresholdDays:     eu.APITokenInactivityThresholdDays,
		EnableAIAgentCollector:              eu.EnableAiAgentCollector,
		BlockAttestationsOnReleasedVersions: eu.BlockAttestationsOnReleasedVersions,
		SkipRunnerEnvVars:                   eu.SkipRunnerEnvVars,
		EnvVarRedaction:                     eu.EnvVarRedaction,
		Suspended:                           eu.Suspended,
	}
}
