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
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/attestation"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/predicate"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/project"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/projectversion"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflow"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflowrun"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/pagination"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
)

var workflowRunRepoTracer = otelx.Tracer("chainloop-controlplane", "data/workflowrun")

type WorkflowRunRepo struct {
	data *Data
	log  *log.Helper
}

func NewWorkflowRunRepo(data *Data, logger log.Logger) biz.WorkflowRunRepo {
	return &WorkflowRunRepo{
		data: data,
		log:  log.NewHelper(logger),
	}
}

func (r *WorkflowRunRepo) Create(ctx context.Context, opts *biz.WorkflowRunRepoCreateOpts) (*biz.WorkflowRunRepoCreateResult, error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.Create")
	defer span.End()

	// Make this outside of the transaction to reduce the size of the blocking transaction
	wf, err := r.data.DB.Workflow.Get(ctx, opts.WorkflowID)
	if err != nil {
		return nil, fmt.Errorf("getting workflow: %w", err)
	}

	var version *ent.ProjectVersion
	if opts.UseLatestVersion {
		// Resolve to the project version with latest=true
		version, err = r.data.DB.ProjectVersion.Query().
			Where(projectversion.ProjectID(wf.ProjectID), projectversion.DeletedAtIsNil(), projectversion.Latest(true)).
			First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return nil, fmt.Errorf("resolving latest version: %w", err)
		}
		if version == nil {
			return nil, biz.NewErrValidationStr("no project version exists; create one before attesting with --latest-version")
		}
	} else {
		// load the version in advance to prevent locking if it already exists
		version, err = r.data.DB.ProjectVersion.Query().
			Where(projectversion.Version(opts.ProjectVersion), projectversion.ProjectID(wf.ProjectID), projectversion.DeletedAtIsNil()).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return nil, fmt.Errorf("checking existing version: %w", err)
		}

		// If RequireExistingVersion is set, fail if the version doesn't exist
		if opts.RequireExistingVersion && version == nil {
			return nil, biz.NewErrValidationStr(fmt.Errorf("project version %q not found", opts.ProjectVersion).Error())
		}
	}

	var p *ent.WorkflowRun
	var versionCreated, versionPromoted bool
	// Create version and workflow in a transaction
	if err = WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		markAsLatest := opts.MarkAsLatest != nil && *opts.MarkAsLatest
		switch {
		case version == nil:
			version, err = createProjectVersionWithTx(ctx, tx, wf.ProjectID, opts.ProjectVersion, true, opts.MarkAsLatest)
			if err != nil {
				return fmt.Errorf("creating version: %w", err)
			}
			versionCreated = true
		case opts.BlockReleasedVersions || markAsLatest:
			// Re-read the version inside the transaction with a row lock so a
			// concurrent release can't slip past these checks.
			fresh, err := tx.ProjectVersion.Query().ForUpdate().
				Where(projectversion.ID(version.ID), projectversion.ProjectID(wf.ProjectID), projectversion.DeletedAtIsNil()).
				Only(ctx)
			if err != nil {
				if ent.IsNotFound(err) {
					return biz.NewErrNotFound("Version")
				}
				return fmt.Errorf("loading version: %w", err)
			}

			// Reject new attestations against an already-released (immutable) version.
			if opts.BlockReleasedVersions && !fresh.Prerelease {
				return biz.NewErrReleasedVersionImmutable(fresh.Version)
			}

			if markAsLatest {
				// Returned unwrapped so that the released-version validation
				// error reads identically here and on the explicit promotion
				// endpoint, which surfaces it to the user verbatim.
				versionPromoted, err = promoteVersionToLatestWithTx(ctx, tx, fresh)
				if err != nil {
					return err
				}
			}
		}

		// Create workflow run
		p, err = tx.WorkflowRun.Create().
			SetWorkflowID(opts.WorkflowID).
			SetOrganizationID(wf.OrganizationID).
			SetVersionID(version.ID).
			SetContractVersionID(opts.SchemaVersionID).
			SetRunURL(opts.RunURL).
			SetRunnerType(opts.RunnerType).
			AddCasBackendIDs(opts.Backends...).
			SetContractRevisionLatest(opts.LatestRevision).
			SetContractRevisionUsed(opts.UsedRevision).
			Save(ctx)
		if err != nil {
			return err
		}

		// Update the workflow with the last run reference
		// incrementing the runs count
		_, err = tx.Workflow.UpdateOneID(wf.ID).
			SetLatestWorkflowRunID(p.ID).
			SetUpdatedAt(time.Now()).
			AddRunsCount(1).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("updating workflow: %w", err)
		}

		// Update the project version if any incrementing the runs count and setting last run timestamp
		_, err = tx.ProjectVersion.UpdateOneID(version.ID).
			AddWorkflowRunCount(1).
			SetLastRunAt(time.Now()).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("updating project version: %w", err)
		}

		return nil
	}); err != nil {
		return nil, err
	}

	run, err := entWrToBizWr(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("converting to biz: %w", err)
	}

	// Reload the project version since the count has changed
	// and the version is not reloaded in the transaction
	version, err = r.data.DB.ProjectVersion.Query().Where(projectversion.ID(version.ID)).First(ctx)
	if err != nil {
		return nil, fmt.Errorf("reloading project version: %w", err)
	}

	project, err := r.data.DB.Project.Query().Where(project.ID(wf.ProjectID)).First(ctx)
	if err != nil {
		return nil, fmt.Errorf("reloading project: %w", err)
	}

	run.ProjectVersion = entProjectVersionToBiz(version)

	return &biz.WorkflowRunRepoCreateResult{
		Project:         entProjectToBiz(project),
		Run:             run,
		VersionCreated:  versionCreated,
		VersionPromoted: versionPromoted,
	}, nil
}

func eagerLoadWorkflowRun(client *ent.Client) *ent.WorkflowRunQuery {
	return client.WorkflowRun.Query().
		WithWorkflow(func(q *ent.WorkflowQuery) { q.WithOrganization().WithProject() }).
		WithVersion().
		WithContractVersion().
		WithCasBackends()
}

func (r *WorkflowRunRepo) FindByID(ctx context.Context, id uuid.UUID) (*biz.WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.FindByID")
	defer span.End()

	run, err := eagerLoadWorkflowRun(r.data.DB).Where(workflowrun.ID(id)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	} else if run == nil {
		return nil, nil
	}

	return entWrToBizWr(ctx, run)
}

// FindByAttestationDigestInOrg returns the workflow run that holds the given attestation digest
// in the given organization, or nil if there is none. The digest index is not unique, so the
// most recent match is returned. The organization is matched on the denormalized
// organization_id column, as in List.
func (r *WorkflowRunRepo) FindByAttestationDigestInOrg(ctx context.Context, orgID uuid.UUID, digest string) (*biz.WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.FindByAttestationDigestInOrg")
	defer span.End()

	run, err := eagerLoadWorkflowRun(r.data.DB).
		Where(
			workflowrun.AttestationDigest(digest),
			workflowrun.OrganizationID(orgID),
		).
		Order(ent.Desc(workflowrun.FieldCreatedAt)).
		First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	} else if run == nil {
		return nil, nil
	}

	return entWrToBizWr(ctx, run)
}

func (r *WorkflowRunRepo) FindByIDInOrg(ctx context.Context, orgID, id uuid.UUID) (*biz.WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.FindByIDInOrg")
	defer span.End()

	run, err := orgScopedQuery(r.data.DB, orgID).
		QueryWorkflows().
		QueryWorkflowruns().Where(workflowrun.ID(id)).
		WithWorkflowAndProject().WithVersion().WithContractVersion().WithCasBackends().
		Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	} else if run == nil {
		return nil, biz.NewErrNotFound("workflow run")
	}

	return entWrToBizWr(ctx, run)
}

// SaveAttestationBundle persists the attestation digest on the workflow run and the bundle bytes
// in the linked attestation row within a single transaction.
func (r *WorkflowRunRepo) SaveAttestationBundle(ctx context.Context, id uuid.UUID, digest string, bundle []byte, blockReleasedVersions bool) error {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.SaveAttestationBundle")
	defer span.End()

	return WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		if err := assertVersionAcceptsAttestationWithTx(ctx, tx, id, blockReleasedVersions); err != nil {
			return err
		}

		if err := tx.WorkflowRun.UpdateOneID(id).SetAttestationDigest(digest).Exec(ctx); err != nil {
			if ent.IsNotFound(err) {
				return biz.NewErrNotFound(fmt.Sprintf("workflow run with id %s not found", id))
			}
			return err
		}

		if err := tx.Attestation.Create().SetBundle(bundle).SetWorkflowrunID(id).Exec(ctx); err != nil {
			return fmt.Errorf("saving bundle: %w", err)
		}
		return nil
	})
}

func (r *WorkflowRunRepo) SaveAttestationDigest(ctx context.Context, id uuid.UUID, digest string, blockReleasedVersions bool) error {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.SaveAttestationDigest")
	defer span.End()

	return WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		if err := assertVersionAcceptsAttestationWithTx(ctx, tx, id, blockReleasedVersions); err != nil {
			return err
		}

		if err := tx.WorkflowRun.UpdateOneID(id).SetAttestationDigest(digest).Exec(ctx); err != nil {
			if ent.IsNotFound(err) {
				return biz.NewErrNotFound(fmt.Sprintf("workflow run with id %s not found", id))
			}
			return err
		}
		return nil
	})
}

// assertVersionAcceptsAttestationWithTx rejects persisting an attestation when
// blockReleasedVersions is set and the run's project version is already
// released (prerelease == false). It locks the version row (FOR UPDATE) so the
// check is atomic with the attestation write that follows in the same
// transaction, serializing against a concurrent release. It is a no-op when
// blockReleasedVersions is false.
func assertVersionAcceptsAttestationWithTx(ctx context.Context, tx *ent.Tx, runID uuid.UUID, blockReleasedVersions bool) error {
	if !blockReleasedVersions {
		return nil
	}

	version, err := tx.WorkflowRun.Query().
		Where(workflowrun.ID(runID)).
		QueryVersion().
		ForUpdate().
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return biz.NewErrNotFound(fmt.Sprintf("workflow run with id %s not found", runID))
		}
		return fmt.Errorf("locking project version: %w", err)
	}

	if !version.Prerelease {
		return biz.NewErrReleasedVersionImmutable(version.Version)
	}

	return nil
}

// UpdatePolicyStatus persists the canonical policy status summary plus the
// legacy has_policy_violations bool (kept populated for back-compat with older
// clients still reading WorkflowRunItem.has_policy_violations).
func (r *WorkflowRunRepo) UpdatePolicyStatus(ctx context.Context, id uuid.UUID, summary *chainloop.PolicyStatusSummary) error {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.UpdatePolicyStatus")
	defer span.End()

	if summary == nil {
		return errors.New("policy status summary is required")
	}

	entStatus, err := policyStatusToEnt(summary.Status)
	if err != nil {
		return err
	}

	update := r.data.DB.WorkflowRun.UpdateOneID(id).
		SetHasPolicyViolations(summary.Violated > 0).
		SetPolicyStatus(entStatus).
		SetPolicyEvaluationsTotal(int32(summary.Total)).
		SetPolicyEvaluationsPassed(int32(summary.Passed)).
		SetPolicyEvaluationsSkipped(int32(summary.Skipped)).
		SetPolicyViolationsCount(int32(summary.Violated)).
		SetPolicyViolationsSuppressed(int32(summary.Suppressed)).
		SetPolicyHasGates(summary.HasGates)

	run, err := update.Save(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	} else if run == nil {
		return biz.NewErrNotFound(fmt.Sprintf("workflow run with id %s not found", id))
	}

	return nil
}

// policyStatusToEnt maps the domain PolicyStatus onto the ent-generated enum.
// PolicyStatusUnspecified collapses to NOT_APPLICABLE so every persisted row
// has a deterministic categorical value.
func policyStatusToEnt(s chainloop.PolicyStatus) (workflowrun.PolicyStatus, error) {
	switch s {
	case chainloop.PolicyStatusNotApplicable, chainloop.PolicyStatusUnspecified:
		return workflowrun.PolicyStatusNOT_APPLICABLE, nil
	case chainloop.PolicyStatusPassed:
		return workflowrun.PolicyStatusPASSED, nil
	case chainloop.PolicyStatusSkipped:
		return workflowrun.PolicyStatusSKIPPED, nil
	case chainloop.PolicyStatusWarning:
		return workflowrun.PolicyStatusWARNING, nil
	case chainloop.PolicyStatusBlocked:
		return workflowrun.PolicyStatusBLOCKED, nil
	case chainloop.PolicyStatusBypassed:
		return workflowrun.PolicyStatusBYPASSED, nil
	default:
		return "", fmt.Errorf("unknown policy status: %q", s)
	}
}

// entToPolicyStatus is the inverse of policyStatusToEnt.
func entToPolicyStatus(s workflowrun.PolicyStatus) chainloop.PolicyStatus {
	switch s {
	case workflowrun.PolicyStatusNOT_APPLICABLE:
		return chainloop.PolicyStatusNotApplicable
	case workflowrun.PolicyStatusPASSED:
		return chainloop.PolicyStatusPassed
	case workflowrun.PolicyStatusSKIPPED:
		return chainloop.PolicyStatusSkipped
	case workflowrun.PolicyStatusWARNING:
		return chainloop.PolicyStatusWarning
	case workflowrun.PolicyStatusBLOCKED:
		return chainloop.PolicyStatusBlocked
	case workflowrun.PolicyStatusBYPASSED:
		return chainloop.PolicyStatusBypassed
	default:
		return chainloop.PolicyStatusUnspecified
	}
}

func (r *WorkflowRunRepo) GetBundle(ctx context.Context, wrID uuid.UUID) ([]byte, error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.GetBundle")
	defer span.End()

	att, err := r.data.DB.Attestation.Query().Where(attestation.WorkflowrunID(wrID)).First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, biz.NewErrNotFound(fmt.Sprintf("attestation for workflow run with id %s not found", wrID))
		}
		return nil, err
	}
	return att.Bundle, nil
}

func (r *WorkflowRunRepo) MarkAsFinished(ctx context.Context, id uuid.UUID, status biz.WorkflowRunStatus, reason string) error {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.MarkAsFinished")
	defer span.End()

	// The status update and the closing event of the timeline are one change
	return WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		run, err := tx.WorkflowRun.Query().Where(workflowrun.ID(id)).Select(workflowrun.FieldState, workflowrun.FieldAttestationDigest).ForUpdate().Only(ctx)
		if err != nil {
			return fmt.Errorf("failed to find workflow run: %w", err)
		}

		if err = tx.WorkflowRun.UpdateOne(run).SetFinishedAt(time.Now()).SetState(status).SetReason(reason).ClearAttestationState().Exec(ctx); err != nil {
			return fmt.Errorf("failed to mark workflow run as finished: %w", err)
		}

		// The store path saves the attestation digest before it finishes the run
		return closeWorkflowRunTimeline(ctx, tx.Client(), id, status, reason, run.AttestationDigest)
	})
}

// closeWorkflowRunTimeline records the event that closes the timeline of a run
func closeWorkflowRunTimeline(ctx context.Context, client *ent.Client, runID uuid.UUID, status biz.WorkflowRunStatus, reason, digest string) error {
	ev := biz.ClosingWorkflowRunEvent(runID, status, reason, digest)
	if ev == nil {
		return nil
	}

	_, err := createWorkflowRunEvent(ctx, client, ev)
	return err
}

// List the runs in an organization, optionally filtered out by workflow
func (r *WorkflowRunRepo) List(ctx context.Context, orgID uuid.UUID, filters *biz.RunListFilters, p *pagination.CursorOptions) (result []*biz.WorkflowRun, cursor string, err error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.List")
	defer span.End()

	if p == nil {
		return nil, "", errors.New("pagination options is required")
	}

	// Org-scoped query uses the denormalized organization_id column for a
	// sargable range scan via the (organization_id, created_at DESC) index.
	// The prior HasWorkflowWith form compiled to a correlated EXISTS that
	// let the planner pick a bad ORDER BY created_at DESC plan. The
	// deleted_at filter still goes via the workflows edge: it's a per-row
	// PK lookup applied after the index narrows the candidate set, so it
	// doesn't reintroduce the planner ambiguity.
	wfPredicates := []predicate.Workflow{workflow.DeletedAtIsNil()}
	if filters != nil && filters.ProjectIDs != nil {
		wfPredicates = append(wfPredicates, workflow.ProjectIDIn(filters.ProjectIDs...))
	}

	q := r.data.DB.WorkflowRun.Query().
		Where(
			workflowrun.OrganizationID(orgID),
			workflowrun.HasWorkflowWith(wfPredicates...),
		).
		Order(ent.Desc(workflowrun.FieldCreatedAt)).
		WithWorkflowAndProject().WithVersion().
		Limit(p.Limit + 1)

	// Append the workflow filter if present
	if filters != nil && filters.WorkflowID != nil {
		q = q.Where(workflowrun.HasWorkflowWith(workflow.ID(*filters.WorkflowID)))
	}

	// Append the state filter if present, i.e only running
	if filters != nil && filters.Status != "" {
		q = q.Where(workflowrun.StateEQ(filters.Status))
	}

	// or the project version
	if filters != nil && filters.VersionID != nil {
		q = q.Where(workflowrun.VersionID(*filters.VersionID))
	}

	// Canonical policy status filter takes precedence over the legacy
	// violations-only filter. Only one is applied to avoid contradictory
	// predicates when a client sends both.
	switch {
	case filters != nil && filters.PolicyStatus != nil:
		entStatus, err := policyStatusToEnt(*filters.PolicyStatus)
		if err != nil {
			return nil, "", err
		}
		q = q.Where(workflowrun.PolicyStatusEQ(entStatus))
	case filters != nil && filters.PolicyViolationsFilter != nil:
		if *filters.PolicyViolationsFilter {
			q = q.Where(workflowrun.HasPolicyViolations(true))
		} else {
			q = q.Where(workflowrun.HasPolicyViolations(false))
		}
	}

	if filters != nil && filters.PolicyHasGates != nil {
		q = q.Where(workflowrun.PolicyHasGates(*filters.PolicyHasGates))
	}

	if p.Cursor != nil {
		q = q.Where(
			func(s *sql.Selector) {
				s.Where(sql.CompositeLT([]string{s.C(workflowrun.FieldCreatedAt), s.C(workflowrun.FieldID)}, p.Cursor.Timestamp, p.Cursor.ID))
			})
	}

	workflowRuns, err := q.All(ctx)
	if err != nil {
		return nil, "", err
	}

	for i, wr := range workflowRuns {
		// Check if there are additional items for another page
		// if so, set the cursor to the last item in the window
		if i == p.Limit {
			prevwr := workflowRuns[i-1]
			cursor = pagination.EncodeCursor(prevwr.CreatedAt, prevwr.ID)
			continue
		}

		r, err := entWrToBizWr(ctx, wr)
		if err != nil {
			return nil, "", fmt.Errorf("failed to convert workflow run: %w", err)
		}
		result = append(result, r)
	}

	return result, cursor, nil
}

func (r *WorkflowRunRepo) ListNotFinishedOlderThan(ctx context.Context, olderThan time.Time, limit int) ([]*biz.WorkflowRun, error) {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.ListNotFinishedOlderThan")
	defer span.End()

	q := r.data.DB.WorkflowRun.Query().WithWorkflow().Where(workflowrun.CreatedAtLTE(olderThan)).Where(workflowrun.StateEQ(biz.WorkflowRunInitialized))
	if limit > 0 {
		q = q.Limit(limit)
	}

	// TODO: Look into adding upper bound on the createdAt column to prevent full table scans
	// For now this is fine especially because we have a composite index
	workflowRuns, err := q.All(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]*biz.WorkflowRun, 0, len(workflowRuns))
	for _, wr := range workflowRuns {
		r, err := entWrToBizWr(ctx, wr)
		if err != nil {
			return nil, fmt.Errorf("failed to convert workflow run: %w", err)
		}

		result = append(result, r)
	}

	return result, nil
}

func (r *WorkflowRunRepo) Expire(ctx context.Context, id uuid.UUID) error {
	ctx, span := otelx.Start(ctx, workflowRunRepoTracer, "WorkflowRunRepo.Expire")
	defer span.End()

	return WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		run, err := tx.WorkflowRun.Query().Where(workflowrun.ID(id)).Select(workflowrun.FieldState).ForUpdate().Only(ctx)
		if err != nil {
			return fmt.Errorf("failed to find workflow run: %w", err)
		}

		// A run that finished during the sweep keeps its status and its closing event, and the sweep skips it
		if run.State != biz.WorkflowRunInitialized {
			return biz.NewErrFailedPreconditionStr("the workflow run is not in progress")
		}

		if err := tx.WorkflowRun.UpdateOne(run).SetState(biz.WorkflowRunExpired).ClearAttestationState().Exec(ctx); err != nil {
			return fmt.Errorf("failed to expire workflow run: %w", err)
		}

		return closeWorkflowRunTimeline(ctx, tx.Client(), id, biz.WorkflowRunExpired, "", "")
	})
}

func entWrToBizWr(ctx context.Context, wr *ent.WorkflowRun) (*biz.WorkflowRun, error) {
	r := &biz.WorkflowRun{
		ID:                     wr.ID,
		CreatedAt:              toTimePtr(wr.CreatedAt),
		FinishedAt:             toTimePtr(wr.FinishedAt),
		State:                  string(wr.State),
		Reason:                 wr.Reason,
		RunURL:                 wr.RunURL,
		RunnerType:             wr.RunnerType,
		CASBackends:            make([]*biz.CASBackend, 0),
		ContractRevisionUsed:   wr.ContractRevisionUsed,
		ContractRevisionLatest: wr.ContractRevisionLatest,
		HasPolicyViolations:    wr.HasPolicyViolations,
		PolicyStatus:           entWrPolicySummary(wr),
		Attestation: &biz.Attestation{
			Digest: wr.AttestationDigest,
		},
	}

	if wr.Attestation != nil {
		r.Attestation.Envelope = wr.Attestation
	}

	if cv := wr.Edges.ContractVersion; cv != nil {
		r.ContractVersionID = cv.ID
	}

	if wf := wr.Edges.Workflow; wf != nil {
		w, err := entWFToBizWF(ctx, wf)
		if err != nil {
			return nil, fmt.Errorf("failed to convert workflow: %w", err)
		}

		r.Workflow = w
	}

	// Load version preloaded or otherwise query it
	if wr.Edges.Version != nil {
		r.ProjectVersion = entProjectVersionToBiz(wr.Edges.Version)
	}

	if backends := wr.Edges.CasBackends; backends != nil {
		for _, b := range backends {
			r.CASBackends = append(r.CASBackends, entCASBackendToBiz(b))
		}
	}

	return r, nil
}

// entWrPolicySummary builds the domain summary from the materialized columns.
// Returns nil when the row predates the materialization change (all columns
// NULL) so callers can tell "never computed" apart from "computed and empty".
func entWrPolicySummary(wr *ent.WorkflowRun) *chainloop.PolicyStatusSummary {
	if wr.PolicyStatus == nil {
		return nil
	}

	s := &chainloop.PolicyStatusSummary{
		Status: entToPolicyStatus(*wr.PolicyStatus),
	}
	if wr.PolicyEvaluationsTotal != nil {
		s.Total = int(*wr.PolicyEvaluationsTotal)
	}
	if wr.PolicyEvaluationsPassed != nil {
		s.Passed = int(*wr.PolicyEvaluationsPassed)
	}
	if wr.PolicyEvaluationsSkipped != nil {
		s.Skipped = int(*wr.PolicyEvaluationsSkipped)
	}
	if wr.PolicyViolationsCount != nil {
		s.Violated = int(*wr.PolicyViolationsCount)
	}
	if wr.PolicyViolationsSuppressed != nil {
		s.Suppressed = int(*wr.PolicyViolationsSuppressed)
	}
	if wr.PolicyHasGates != nil {
		s.HasGates = *wr.PolicyHasGates
	}
	return s
}
