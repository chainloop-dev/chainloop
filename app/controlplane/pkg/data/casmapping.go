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

package data

import (
	"context"
	"fmt"
	"slices"

	"entgo.io/ent/dialect/sql"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/casbackend"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/casmapping"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/predicate"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/project"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflowrun"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
)

var casMappingRepoTracer = otelx.Tracer("chainloop-controlplane", "data/casmapping")

type CASMappingRepo struct {
	data           *Data
	log            *log.Helper
	casBackendrepo biz.CASBackendRepo
}

func NewCASMappingRepo(data *Data, cbRepo biz.CASBackendRepo, logger log.Logger) biz.CASMappingRepo {
	return &CASMappingRepo{
		data:           data,
		log:            log.NewHelper(logger),
		casBackendrepo: cbRepo,
	}
}

func (r *CASMappingRepo) Create(ctx context.Context, digest string, casBackendID uuid.UUID, opts *biz.CASMappingCreateOpts) (*biz.CASMapping, error) {
	ctx, span := otelx.Start(ctx, casMappingRepoTracer, "CASMappingRepo.Create")
	defer span.End()

	orgID, err := r.validateTarget(ctx, casBackendID, opts)
	if err != nil {
		return nil, err
	}

	mapping, err := newCASMappingCreate(r.data.DB.CASMapping, digest, casBackendID, orgID, opts).Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create casMapping: %w", err)
	}

	// reload to get the edges
	return r.findByID(ctx, mapping.ID)
}

func (r *CASMappingRepo) CreateBulk(ctx context.Context, digests []string, casBackendID uuid.UUID, opts *biz.CASMappingCreateOpts) error {
	ctx, span := otelx.Start(ctx, casMappingRepoTracer, "CASMappingRepo.CreateBulk")
	defer span.End()

	orgID, err := r.validateTarget(ctx, casBackendID, opts)
	if err != nil {
		return err
	}

	return WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		for chunk := range slices.Chunk(digests, bulkChunkSize) {
			builders := make([]*ent.CASMappingCreate, 0, len(chunk))
			for _, digest := range chunk {
				builders = append(builders, newCASMappingCreate(tx.CASMapping, digest, casBackendID, orgID, opts))
			}

			if err := tx.CASMapping.CreateBulk(builders...).Exec(ctx); err != nil {
				return fmt.Errorf("failed to create casMappings: %w", err)
			}
		}

		return nil
	})
}

func newCASMappingCreate(client *ent.CASMappingClient, digest string, casBackendID, orgID uuid.UUID, opts *biz.CASMappingCreateOpts) *ent.CASMappingCreate {
	create := client.Create().SetDigest(digest).SetCasBackendID(casBackendID).SetOrganizationID(orgID)
	if opts != nil {
		create.SetNillableProjectID(opts.ProjectID).
			SetNillableProductID(opts.ProductID).
			SetNillableWorkflowRunID(opts.WorkflowRunID)
	}

	return create
}

// validateTarget checks that the backend, workflow run and project of a mapping exist, and returns
// the organization of the backend, which is the one that owns the mapping.
func (r *CASMappingRepo) validateTarget(ctx context.Context, casBackendID uuid.UUID, opts *biz.CASMappingCreateOpts) (uuid.UUID, error) {
	casBackend, err := r.casBackendrepo.FindByID(ctx, casBackendID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to find cas backend: %w", err)
	} else if casBackend == nil {
		return uuid.Nil, fmt.Errorf("cas backend not found")
	}

	// workflow_run_id has no DB-level foreign key, so validate the referenced run exists to avoid
	// creating a mapping that points to a non-existent workflow run.
	if opts != nil && opts.WorkflowRunID != nil {
		exists, err := r.data.DB.WorkflowRun.Query().Where(workflowrun.ID(*opts.WorkflowRunID)).Exist(ctx)
		if err != nil {
			return uuid.Nil, fmt.Errorf("failed to check workflow run: %w", err)
		} else if !exists {
			return uuid.Nil, biz.NewErrNotFound("workflow run")
		}
	}

	// project_id is not enforced at the database level, so an ID that belongs to no project (a
	// project version ID, for instance) writes cleanly. Validate it here: a mapping whose project_id
	// is not a live project of the backend's organization can never match the
	// "organization_id = <org> AND project_id IN (<visible projects>)" filter used by
	// FindByDigestInOrgs, making the artifact undownloadable for every role with RBAC enabled.
	if opts != nil && opts.ProjectID != nil {
		exists, err := r.data.DB.Project.Query().Where(
			project.ID(*opts.ProjectID),
			project.OrganizationID(casBackend.OrganizationID),
			project.DeletedAtIsNil(),
		).Exist(ctx)
		if err != nil {
			return uuid.Nil, fmt.Errorf("failed to check project: %w", err)
		} else if !exists {
			return uuid.Nil, biz.NewErrNotFound(fmt.Sprintf("project %s in organization %s", opts.ProjectID, casBackend.OrganizationID))
		}
	}

	return casBackend.OrganizationID, nil
}

// FindByDigestInOrgs returns a single CAS mapping for the digest that is reachable through one of
// the given organizations, honouring resource-level RBAC when a scope is provided for an org. The
// mapping stored in the default backend is preferred; ties break on the oldest mapping for a stable
// result. It returns (nil, nil) when no accessible mapping exists.
//
// The selection is performed entirely in the database with a LIMIT 1, so the cost is independent of
// how many mappings a digest accumulates (e.g. the same artifact pushed across thousands of runs).
func (r *CASMappingRepo) FindByDigestInOrgs(ctx context.Context, digest string, orgs []uuid.UUID, scopes biz.RBACScopes) (*biz.CASMapping, error) {
	ctx, span := otelx.Start(ctx, casMappingRepoTracer, "CASMappingRepo.FindByDigestInOrgs")
	defer span.End()

	if len(orgs) == 0 {
		return nil, nil
	}

	// Build an OR of per-org predicates. When an org has RBAC enabled (its key is present in
	// scopes) the mapping must be scoped to a project or a product the subject can see; otherwise
	// the whole org is accessible.
	orgPreds := make([]predicate.CASMapping, 0, len(orgs))
	for _, o := range orgs {
		scope, rbacEnabled := scopes[o]
		if !rbacEnabled {
			orgPreds = append(orgPreds, casmapping.OrganizationID(o))
			continue
		}

		// A subject with no visible resources must match nothing: ent renders an IN with no
		// arguments as FALSE, so an empty scope yields "FALSE OR FALSE".
		orgPreds = append(orgPreds, casmapping.And(
			casmapping.OrganizationID(o),
			casmapping.Or(
				casmapping.ProjectIDIn(scope.ProjectIDs...),
				casmapping.ProductIDIn(scope.ProductIDs...),
			),
		))
	}

	m, err := r.findOnePreferringDefault(ctx, casmapping.Digest(digest), casmapping.Or(orgPreds...))
	if err != nil || m == nil {
		return nil, err
	}

	return entCASMappingToBiz(m)
}

// ListByDigestInOrg returns every CAS mapping for the digest within the given organization, with no
// RBAC filtering applied. Mappings pointing to a (soft) deleted backend are left out, as they can
// no longer serve the artifact.
func (r *CASMappingRepo) ListByDigestInOrg(ctx context.Context, digest string, orgID uuid.UUID) ([]*biz.CASMapping, error) {
	ctx, span := otelx.Start(ctx, casMappingRepoTracer, "CASMappingRepo.ListByDigestInOrg")
	defer span.End()

	mappings, err := r.queryServiceable(casmapping.Digest(digest), casmapping.OrganizationID(orgID)).
		Order(casmapping.ByCreatedAt(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to query cas mappings by digest: %w", err)
	}

	result := make([]*biz.CASMapping, 0, len(mappings))
	for _, m := range mappings {
		bizMapping, err := entCASMappingToBiz(m)
		if err != nil {
			return nil, err
		}
		result = append(result, bizMapping)
	}

	return result, nil
}

// queryServiceable narrows a CAS mapping query down to the mappings matching the given predicates
// that can still serve their artifact, with the backend eager-loaded so the result can be mapped to
// the biz layer.
func (r *CASMappingRepo) queryServiceable(preds ...predicate.CASMapping) *ent.CASMappingQuery {
	return r.data.DB.CASMapping.Query().
		Where(preds...).
		// Never return a mapping whose backend has been (soft) deleted; it cannot serve downloads.
		Where(casmapping.HasCasBackendWith(casbackend.DeletedAtIsNil())).
		WithCasBackend()
}

// findOnePreferringDefault returns the first CAS mapping matching the given predicates, preferring
// the one stored in the default backend and breaking ties on the oldest mapping. It returns
// (nil, nil) when nothing matches.
func (r *CASMappingRepo) findOnePreferringDefault(ctx context.Context, preds ...predicate.CASMapping) (*ent.CASMapping, error) {
	ctx, span := otelx.Start(ctx, casMappingRepoTracer, "CASMappingRepo.findOnePreferringDefault")
	defer span.End()

	m, err := r.queryServiceable(preds...).
		Order(
			casmapping.ByCasBackendField(casbackend.FieldDefault, sql.OrderDesc()),
			casmapping.ByCreatedAt(sql.OrderAsc()),
		).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to find cas mapping: %w", err)
	}

	return m, nil
}

// FindByID finds a CAS Mapping by ID
// If not found, returns nil and no error
func (r *CASMappingRepo) findByID(ctx context.Context, id uuid.UUID) (*biz.CASMapping, error) {
	backend, err := r.data.DB.CASMapping.Query().WithCasBackend().
		Where(casmapping.ID(id)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	} else if backend == nil {
		return nil, nil
	}

	return entCASMappingToBiz(backend)
}

func entCASMappingToBiz(input *ent.CASMapping) (*biz.CASMapping, error) {
	if input == nil {
		return nil, nil
	}

	// Make sure that the casBackend and the WorkflowRun edges are loaded
	casBackend, err := input.Edges.CasBackendOrErr()
	if err != nil {
		return nil, fmt.Errorf("failed to get cas backend: %w", err)
	}

	return &biz.CASMapping{
		ID:            input.ID,
		Digest:        input.Digest,
		CASBackend:    entCASBackendToBiz(casBackend),
		WorkflowRunID: input.WorkflowRunID,
		OrgID:         input.OrganizationID,
		CreatedAt:     toTimePtr(input.CreatedAt),
		ProjectID:     input.ProjectID,
		ProductID:     input.ProductID,
	}, nil
}
