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
	"bytes"
	"cmp"
	"context"
	"fmt"
	"slices"

	"entgo.io/ent/dialect/sql"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/predicate"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/project"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/projectversion"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/referrer"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/referrerreference"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflow"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflowrun"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/pagination"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"golang.org/x/exp/maps"
)

var referrerRepoTracer = otelx.Tracer("chainloop-controlplane", "data/referrer")

type ReferrerRepo struct {
	data         *Data
	log          *log.Helper
	workflowRepo biz.WorkflowRepo
}

func NewReferrerRepo(data *Data, wfRepo biz.WorkflowRepo, logger log.Logger) biz.ReferrerRepo {
	return &ReferrerRepo{
		data:         data,
		log:          log.NewHelper(logger),
		workflowRepo: wfRepo,
	}
}

// storedReferrerMap holds the ID and creation time of each stored referrer, by MapID.
type storedReferrerMap map[string]*ent.Referrer

func (r *ReferrerRepo) Save(ctx context.Context, referrers []*biz.Referrer, workflowID uuid.UUID) (err error) {
	ctx, span := otelx.Start(ctx, referrerRepoTracer, "ReferrerRepo.Save")
	defer span.End()

	// find the workflow
	wf, err := r.workflowRepo.FindByID(ctx, workflowID)
	if err != nil {
		return fmt.Errorf("failed to find workflow: %w", err)
	} else if wf == nil {
		return biz.NewErrNotFound("workflow")
	}

	// The order is the same in all the requests, so that concurrent ones that share referrers wait
	// for each other and do not deadlock.
	referrers = slices.SortedFunc(slices.Values(referrers), func(a, b *biz.Referrer) int {
		return cmp.Compare(a.MapID(), b.MapID())
	})
	referrers = slices.CompactFunc(referrers, func(a, b *biz.Referrer) bool { return a.MapID() == b.MapID() })

	storedMap, err := r.upsertReferrers(ctx, referrers)
	if err != nil {
		return err
	}

	if err := r.attachWorkflow(ctx, storedMap, workflowID); err != nil {
		return err
	}

	return r.upsertReferences(ctx, referrers, storedMap, wf.OrgID)
}

// Plain SQL because ent cannot order the rows of a many-to-many insert
var attachWorkflowQuery = fmt.Sprintf(`INSERT INTO %s (%s, %s)
SELECT id, $1 FROM unnest($2::uuid[]) AS id ORDER BY id
ON CONFLICT DO NOTHING`, referrer.WorkflowsTable, referrer.WorkflowsPrimaryKey[0], referrer.WorkflowsPrimaryKey[1])

func (r *ReferrerRepo) attachWorkflow(ctx context.Context, storedMap storedReferrerMap, workflowID uuid.UUID) error {
	ids := make([]string, 0, len(storedMap))
	for _, ref := range storedMap {
		ids = append(ids, ref.ID.String())
	}

	if _, err := r.data.SQLDB.ExecContext(ctx, attachWorkflowQuery, workflowID, ids); err != nil {
		return fmt.Errorf("failed to attach referrers to workflow: %w", err)
	}

	return nil
}

// upsertReferrers creates the referrers that do not exist yet and returns all of them as stored
func (r *ReferrerRepo) upsertReferrers(ctx context.Context, referrers []*biz.Referrer) (storedReferrerMap, error) {
	storedMap := make(storedReferrerMap, len(referrers))

	for chunk := range slices.Chunk(referrers, bulkChunkSize) {
		builders := make([]*ent.ReferrerCreate, 0, len(chunk))
		digests := make([]string, 0, len(chunk))
		for _, ref := range chunk {
			digests = append(digests, ref.Digest)
			builders = append(builders, r.data.DB.Referrer.Create().
				SetDigest(ref.Digest).SetKind(ref.Kind).SetDownloadable(ref.Downloadable).
				SetMetadata(ref.Metadata).SetAnnotations(ref.Annotations))
		}

		// All the fields are immutable, so there is nothing to update in an existing row. An update
		// would lock it, and deadlock with the foreign key checks of concurrent requests.
		if err := r.data.DB.Referrer.CreateBulk(builders...).
			OnConflictColumns(referrer.FieldDigest, referrer.FieldKind).
			DoNothing().Exec(ctx); err != nil {
			return nil, fmt.Errorf("failed to create referrers: %w", err)
		}

		stored, err := r.data.DB.Referrer.Query().
			Select(referrer.FieldID, referrer.FieldCreatedAt, referrer.FieldDigest, referrer.FieldKind).
			Where(referrer.DigestIn(digests...)).All(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to load referrers: %w", err)
		}

		// A digest can also have referrers of other kinds, which are not part of the input
		byMapID := make(storedReferrerMap, len(stored))
		for _, ref := range stored {
			byMapID[(&biz.Referrer{Digest: ref.Digest, Kind: ref.Kind}).MapID()] = ref
		}

		for _, ref := range chunk {
			storedRef, ok := byMapID[ref.MapID()]
			if !ok {
				return nil, fmt.Errorf("referrer %v not found", ref)
			}

			storedMap[ref.MapID()] = storedRef
		}
	}

	return storedMap, nil
}

func (r *ReferrerRepo) upsertReferences(ctx context.Context, referrers []*biz.Referrer, storedMap storedReferrerMap, orgID uuid.UUID) error {
	var references []*ent.ReferrerReferenceCreate
	for _, parentRef := range referrers {
		parent := storedMap[parentRef.MapID()]
		seen := make(map[uuid.UUID]struct{}, len(parentRef.References))
		for _, ref := range parentRef.References {
			target, ok := storedMap[ref.MapID()]
			if !ok {
				return fmt.Errorf("referrer %v not found", ref)
			}

			// An upsert cannot touch the same row twice in one statement
			if _, ok := seen[target.ID]; ok {
				continue
			}
			seen[target.ID] = struct{}{}

			// The reference carries the creation time of the referrer it points to and the
			// organization of the attestation being stored, so that the references of a referrer
			// can be paged newest first, per organization, from an index.
			references = append(references, r.data.DB.ReferrerReference.Create().
				SetReferrerID(parent.ID).
				SetReferredByID(target.ID).
				SetCreatedAt(target.CreatedAt).
				SetOrganizationID(orgID))
		}
	}

	// A reference that exists already keeps its organization if it was stored in the same one. If an
	// attestation in another organization stores it again, for example the same attestation pushed to
	// a run in another organization, the reference belongs to both: it loses its organization, so that
	// it is read in every organization. A reference with no organization is left as it is, so storing
	// it again writes nothing.
	storedOrg := referrerreference.Table + "." + referrerreference.FieldOrganizationID
	for chunk := range slices.Chunk(references, bulkChunkSize) {
		if err := r.data.DB.ReferrerReference.CreateBulk(chunk...).
			OnConflict(
				sql.ConflictColumns(referrerreference.FieldReferrerID, referrerreference.FieldReferredByID),
				sql.UpdateWhere(sql.ExprP(fmt.Sprintf("%s IS NOT NULL AND %s IS DISTINCT FROM excluded.%s",
					storedOrg, storedOrg, referrerreference.FieldOrganizationID))),
			).
			Update(func(u *ent.ReferrerReferenceUpsert) { u.ClearOrganizationID() }).
			Exec(ctx); err != nil {
			return fmt.Errorf("failed to create referrer relationships: %w", err)
		}
	}

	return nil
}

// Check if a given referrer by digest exist. The query can be scoped further down if needed by providing the kind or visibility status
func (r *ReferrerRepo) Exist(ctx context.Context, digest string, filters ...biz.GetFromRootFilter) (bool, error) {
	ctx, span := otelx.Start(ctx, referrerRepoTracer, "ReferrerRepo.Exist")
	defer span.End()

	opts := &biz.GetFromRootFilters{}
	for _, f := range filters {
		f(opts)
	}

	query := r.data.DB.Referrer.Query().Where(referrer.DigestEQ(digest))
	// We might be filtering by the rootKind, this will prevent ambiguity
	if opts.RootKind != nil {
		query = query.Where(referrer.Kind(*opts.RootKind))
	}

	return query.Exist(ctx)
}

func (r *ReferrerRepo) GetFromRoot(ctx context.Context, digest string, orgIDs []uuid.UUID, p *pagination.CursorOptions, filters ...biz.GetFromRootFilter) (*biz.StoredReferrer, string, error) {
	ctx, span := otelx.Start(ctx, referrerRepoTracer, "ReferrerRepo.GetFromRoot")
	defer span.End()

	opts := &biz.GetFromRootFilters{}
	for _, f := range filters {
		f(opts)
	}

	// Find the referrer from its digest + artifactType (optional)
	// if there is more than 1 item we return ReferrerAmbiguous error
	// filter by the allowed organizations and by the visibility of the attached workflows if needed
	predicateReferrer := []predicate.Referrer{
		referrer.Digest(digest),
	}

	// We might be filtering by the rootKind, this will prevent ambiguity
	if opts.RootKind != nil {
		predicateReferrer = append(predicateReferrer, referrer.Kind(*opts.RootKind))
	}

	// Attach the visibility predicate
	predicateReferrer = append(predicateReferrer, referrerVisibleToOrgs(orgIDs))

	// If a project filter is requested, attach it as a subquery predicate. An attestation root
	// matches only when its digest is one of the attestation_digests produced by a workflow run
	// in the requested project (and, when set, version). Non-attestation roots pass through here
	// and are validated later through their references. The cost is independent of how many
	// runs the project has — Postgres executes it as a single semi-join, no Go-side digest list.
	var projectPred predicate.Referrer
	if opts.ProjectName != nil && *opts.ProjectName != "" {
		version := ""
		if opts.ProjectVersion != nil {
			version = *opts.ProjectVersion
		}
		projectPred = r.projectScopePredicate(*opts.ProjectName, version, orgIDs, opts.ProjectIDs)
		predicateReferrer = append(predicateReferrer, referrer.Or(
			referrer.KindNEQ(biz.ReferrerAttestationType),
			projectPred,
		))
	}

	refs, err := r.data.DB.Referrer.Query().Where(predicateReferrer...).WithWorkflows(onlyLiveWorkflows).All(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("failed to query referrer: %w", err)
	}

	// No items found
	if numrefs := len(refs); numrefs == 0 {
		return nil, "", nil
	} else if numrefs > 1 {
		// if there is more than 1 item with the same digest+artifactType we will fail
		var kinds []string
		for _, r := range refs {
			kinds = append(kinds, r.Kind)
		}
		return nil, "", biz.NewErrReferrerAmbiguous(digest, kinds)
	}

	// Find the referrer recursively starting from the root
	res, nextCursor, err := r.doGet(ctx, refs[0], orgIDs, opts.ProjectIDs, projectPred, p, 0)
	if err != nil && !biz.IsErrUnauthorized(err) {
		return nil, "", fmt.Errorf("failed to get referrer: %w", err)
	}

	return res, nextCursor, nil
}

// projectScopePredicate returns a predicate matching referrers whose digest is the attestation
// digest of a workflow run in the requested project (and, when non-empty, version), visible to
// the caller. The predicate compiles to a SQL subquery rather than materializing a digest list in
// Go, so the request carries no per-run data however many runs the project has.
//
// Visibility mirrors isReferrerVisible: a run is included when its workflow's project is in the
// caller's RBAC-visible set. visibleProjectsMap follows the existing convention — an org entry
// present means RBAC applies for that org and only the listed project IDs are visible; an org
// absent means no RBAC restriction.
func (r *ReferrerRepo) projectScopePredicate(projectName, version string, orgIDs []uuid.UUID, visibleProjectsMap map[uuid.UUID][]uuid.UUID) predicate.Referrer {
	versionPredicates := []predicate.ProjectVersion{
		projectversion.DeletedAtIsNil(),
		projectversion.HasProjectWith(
			project.NameEQ(projectName),
			project.DeletedAtIsNil(),
		),
	}
	if version != "" {
		versionPredicates = append(versionPredicates, projectversion.VersionEQ(version))
	}
	runPredicates := []predicate.WorkflowRun{
		workflowrun.AttestationDigestNEQ(""),
		workflowrun.HasVersionWith(versionPredicates...),
	}

	// Visibility — same semantics as isReferrerVisible: the run's workflow project must be in the
	// caller's RBAC-visible set. If no project is visible in any allowed org, nothing matches.
	rbacScope := projectVisibilityPredicate(orgIDs, visibleProjectsMap)
	if rbacScope == nil {
		return func(s *sql.Selector) { s.Where(sql.False()) }
	}
	runPredicates = append(runPredicates, workflowrun.HasWorkflowWith(
		workflow.DeletedAtIsNil(),
		workflow.HasProjectWith(rbacScope),
	))

	return func(s *sql.Selector) {
		t := sql.Table(workflowrun.Table)
		sub := sql.Select(t.C(workflowrun.FieldAttestationDigest)).From(t)
		for _, p := range runPredicates {
			p(sub)
		}
		s.Where(sql.In(s.C(referrer.FieldDigest), sub))
	}
}

// referrerVisibleToOrgs matches a referrer that is attached to at least one live workflow in the
// given organizations.
//
// It is written by hand rather than with referrer.HasWorkflowsWith because the generated form
// renders as `id IN (subquery)`, which describes a set to build rather than a condition to test.
// Correlating the subquery to the referrer row says what is meant: for this referrer, does such a
// workflow exist. The organization is matched on the workflow's own column rather than through a
// nested relation predicate, which Ent renders back into the uncorrelated shape.
func referrerVisibleToOrgs(orgIDs []uuid.UUID) predicate.Referrer {
	orgs := make([]any, 0, len(orgIDs))
	for _, id := range orgIDs {
		orgs = append(orgs, id)
	}

	return func(s *sql.Selector) {
		joinTable := sql.Table(referrer.WorkflowsTable).As("visible_rw")
		workflows := sql.Table(referrer.WorkflowsInverseTable).As("visible_wf")
		sub := sql.Dialect(s.Dialect()).
			Select(joinTable.C(referrer.WorkflowsPrimaryKey[0])).
			From(joinTable).
			Join(workflows).
			On(joinTable.C(referrer.WorkflowsPrimaryKey[1]), workflows.C(workflow.FieldID)).
			Where(sql.And(
				sql.ColumnsEQ(joinTable.C(referrer.WorkflowsPrimaryKey[0]), s.C(referrer.FieldID)),
				sql.IsNull(workflows.C(workflow.FieldDeletedAt)),
				sql.In(workflows.C(workflow.FieldOrganizationID), orgs...),
			))
		s.Where(sql.Exists(sub))
	}
}

// onlyLiveWorkflows leaves soft-deleted workflows out of the loaded workflow edges. The visibility
// check reads the projects and organizations from those edges, and a deleted workflow must never
// make a referrer visible.
func onlyLiveWorkflows(q *ent.WorkflowQuery) {
	q.Where(workflow.DeletedAtIsNil())
}

// projectVisibilityPredicate builds a project predicate that accepts a project iff it belongs to
// one of the allowed orgs AND, when RBAC applies to that org, the project is in the caller's
// visible set. Returns nil when no org grants any project visibility, so callers can treat that
// as "nothing is visible".
//
// A caller reaches a project one of two ways, so the predicate has at most two branches:
// every project of an org whose role carries no project restriction, or an individually
// granted project in an org whose role does. Each branch is emitted once for the whole set
// of orgs rather than once per org, which keeps the filter a constant size: a disjunction
// that grows with the caller's org count stops the planner from using the root's index and
// turns the surrounding referrer query into a full scan.
//
// The second branch matches (org, project) pairs rather than the two sets independently.
// Intersecting the sets would also admit a project that belongs to one of the caller's
// restricted orgs and happens to be granted in another, which is not a grant the caller
// holds. Pairs cannot express that, and they keep the branch a single condition.
func projectVisibilityPredicate(orgIDs []uuid.UUID, visibleProjectsMap map[uuid.UUID][]uuid.UUID) predicate.Project {
	unrestrictedOrgs := make([]uuid.UUID, 0, len(orgIDs))
	grants := make([]projectGrant, 0, len(orgIDs))
	for _, orgID := range orgIDs {
		visible, restricted := visibleProjectsMap[orgID]
		if !restricted {
			unrestrictedOrgs = append(unrestrictedOrgs, orgID)
			continue
		}
		// Restricted: nothing in this org is visible beyond the projects granted in it,
		// so an org with no grants contributes nothing.
		for _, projectID := range visible {
			grants = append(grants, projectGrant{orgID: orgID, projectID: projectID})
		}
	}

	predicates := make([]predicate.Project, 0, 2)
	if len(unrestrictedOrgs) > 0 {
		// The org is a column on the project row, so this needs no subquery.
		predicates = append(predicates, project.OrganizationIDIn(unrestrictedOrgs...))
	}
	if len(grants) > 0 {
		predicates = append(predicates, projectGrantsPredicate(grants))
	}

	switch len(predicates) {
	case 0:
		return nil
	case 1:
		return predicates[0]
	default:
		return project.Or(predicates...)
	}
}

// projectGrant is a project the caller may see and the org the grant was recorded under.
type projectGrant struct {
	orgID, projectID uuid.UUID
}

// projectGrantsPredicate matches a project iff it is one of the granted projects AND sits in the
// org that grant was recorded under, as a single (organization_id, id) IN ((..), (..)) condition.
func projectGrantsPredicate(grants []projectGrant) predicate.Project {
	return func(s *sql.Selector) {
		s.Where(sql.P().Append(func(b *sql.Builder) {
			b.Wrap(func(nb *sql.Builder) {
				nb.IdentComma(s.C(project.FieldOrganizationID), s.C(project.FieldID))
			})
			b.WriteString(" IN ")
			b.Wrap(func(nb *sql.Builder) {
				for i, g := range grants {
					if i > 0 {
						nb.Comma()
					}
					nb.Wrap(func(vb *sql.Builder) {
						vb.Args(g.orgID, g.projectID)
					})
				}
			})
		}))
	}
}

// max number of recursive levels to traverse
// we just care about 1 level, i.e att -> commit, or commit -> attestation
// we also need to limit this because there might be cycles
const maxTraverseLevels = 1

func (r *ReferrerRepo) doGet(ctx context.Context, root *ent.Referrer, allowedOrgs []uuid.UUID, visibleProjectsMap map[uuid.UUID][]uuid.UUID, projectPred predicate.Referrer, p *pagination.CursorOptions, level int) (*biz.StoredReferrer, string, error) {
	// Assemble the referrer to return
	res := &biz.StoredReferrer{
		ID:        root.ID,
		CreatedAt: toTimePtr(root.CreatedAt),
		Referrer: &biz.Referrer{
			Digest:       root.Digest,
			Kind:         root.Kind,
			Downloadable: root.Downloadable,
			Metadata:     root.Metadata,
			Annotations:  root.Annotations,
		},
	}

	// add additional information related to the workflows
	projectsByOrg := hydrateWorkflowsInfo(root, res)

	// check that, if RBAC is required, the user has visibility on the artifact in at least 1 org/project
	if visible := isReferrerVisible(projectsByOrg, allowedOrgs, visibleProjectsMap); !visible {
		return nil, "", biz.NewErrUnauthorizedStr("referrer not allowed")
	}

	// When a project filter is active, an attestation root has already been filtered by the
	// initial referrer lookup (the projectPred subquery), so it is guaranteed to belong to the
	// requested project here. A material root passes that lookup unconditionally and is
	// validated through its references below (or via the pagination-independent existence
	// check after the references query).
	projectFilterActive := projectPred != nil

	// Next: We'll find the references recursively up to a max of maxTraverseLevels levels
	if level >= maxTraverseLevels {
		return res, "", nil
	}

	// Find the references and call recursively filtered out by the allowed organizations
	// and by the visibility if needed
	predicateReferrer := []predicate.Referrer{}

	// Attach the visibility predicate
	predicateReferrer = append(predicateReferrer, referrerVisibleToOrgs(allowedOrgs))

	// When scoping to a project, attestation references must belong to that project (optionally
	// narrowed to a version). Non-attestation references (materials/subjects) are kept as-is:
	// they inherit the project through the attestation that references them.
	if projectFilterActive {
		predicateReferrer = append(predicateReferrer, referrer.Or(
			referrer.KindNEQ(biz.ReferrerAttestationType),
			projectPred,
		))
	}

	// Defense-in-depth: if the caller did not supply pagination options, fall back
	// to the package-wide default instead of emitting an unbounded query. This
	// guarantees the response is bounded even when a future biz-layer caller
	// forgets to pass options through — see chainloop-dev/chainloop#2890.
	if p == nil {
		p = &pagination.CursorOptions{Limit: pagination.DefaultCursorLimit}
	}

	rows, err := r.referencesPage(ctx, root.ID, allowedOrgs, predicateReferrer, p)
	if err != nil {
		return nil, "", err
	}

	// Determine if there is a next page and encode the cursor
	var nextCursor string
	if len(rows) > p.Limit {
		lastVisible := rows[p.Limit-1]
		nextCursor = pagination.EncodeCursor(lastVisible.CreatedAt, lastVisible.ReferredByID)
		rows = rows[:p.Limit]
	}

	// Add the references to the result
	for _, row := range rows {
		reference := row.Edges.ReferredBy
		// A referrer deleted since the page was read is left out. It still counts for the cursor
		// above, so the next page starts after it.
		if reference == nil {
			continue
		}
		// Call recursively the function — pagination only applies to the first level
		ref, _, err := r.doGet(ctx, reference, allowedOrgs, visibleProjectsMap, projectPred, nil, level+1)
		if err != nil && !biz.IsErrUnauthorized(err) {
			return nil, "", fmt.Errorf("failed to get referrer: %w", err)
		}

		if ref != nil {
			res.References = append(res.References, ref)
		}
	}

	// A non-attestation root (a material/subject) belongs to the requested project only if it
	// is referenced by at least one attestation in that project (or in the specific version,
	// if one was requested). When the current page yields no references we cannot conclude
	// absence from the page alone (a later page can be empty simply because we paged past the
	// results), so we run a pagination-independent existence check before rejecting the root.
	if projectFilterActive && level == 0 && root.Kind != biz.ReferrerAttestationType && len(res.References) == 0 {
		// It reads the same references as the pages: those stored in the allowed organizations,
		// or with no organization.
		inProject, err := r.data.DB.ReferrerReference.Query().
			Where(
				referrerreference.ReferrerID(root.ID),
				referenceStoredInOrgs(allowedOrgs),
				referrerreference.HasReferredByWith(
					referrer.KindEQ(biz.ReferrerAttestationType),
					projectPred,
					referrerVisibleToOrgs(allowedOrgs),
				),
			).
			Exist(ctx)
		if err != nil {
			return nil, "", fmt.Errorf("failed to validate project membership: %w", err)
		}
		if !inProject {
			return nil, "", biz.NewErrUnauthorizedStr("referrer not part of the requested project")
		}
	}

	return res, nextCursor, nil
}

// referencesPage returns up to p.Limit+1 references of the root, newest first, with the referenced
// referrer and its workflows loaded on the first p.Limit. The extra row tells the caller that there
// is a next page. A row whose referrer was deleted in between has no referrer loaded.
//
// The rows carry the creation time of the referrer they point to and the organization that stored
// them, and the index on (referrer_id, organization_id, created_at DESC, referred_by_id DESC)
// returns the references of one organization in page order. So the database reads one range per
// allowed organization, plus the range of references with no organization, and stops each range
// after the page, instead of sorting every reference of the root. A material shared by many
// attestations has tens of thousands, mostly stored in other organizations. The ranges are merged
// here, and each row is in one range only.
//
// Inside each range, the referenced referrer is checked against the predicates row by row:
// HasReferredByWith renders a correlated EXISTS, which keeps the query on the index. The check
// still applies to references with an organization, because a workflow can be deleted.
func (r *ReferrerRepo) referencesPage(ctx context.Context, rootID uuid.UUID, allowedOrgs []uuid.UUID, predicateReferrer []predicate.Referrer, p *pagination.CursorOptions) ([]*ent.ReferrerReference, error) {
	limit := p.Limit + 1 // fetch limit+1 to detect next page

	ranges := make([]predicate.ReferrerReference, 0, len(allowedOrgs)+1)
	ranges = append(ranges, referrerreference.OrganizationIDIsNil())
	// One range per distinct organization, or a reference would be returned twice
	for _, orgID := range slices.Compact(slices.SortedFunc(slices.Values(allowedOrgs), func(a, b uuid.UUID) int {
		return bytes.Compare(a[:], b[:])
	})) {
		ranges = append(ranges, referrerreference.OrganizationID(orgID))
	}

	var rows []*ent.ReferrerReference
	for _, inRange := range ranges {
		q := r.data.DB.ReferrerReference.Query().
			Where(
				referrerreference.ReferrerID(rootID),
				inRange,
				referrerreference.HasReferredByWith(predicateReferrer...),
			).
			Order(
				referrerreference.ByCreatedAt(sql.OrderDesc()),
				referrerreference.ByReferredByID(sql.OrderDesc()),
			).
			Limit(limit)

		if p.Cursor != nil {
			q = q.Where(func(s *sql.Selector) {
				s.Where(sql.CompositeLT(
					[]string{s.C(referrerreference.FieldCreatedAt), s.C(referrerreference.FieldReferredByID)},
					p.Cursor.Timestamp, p.Cursor.ID,
				))
			})
		}

		page, err := q.All(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to query references: %w", err)
		}
		rows = append(rows, page...)
	}

	// Merge the ranges in the order of the index: newest first, then by referenced ID, descending.
	// Postgres compares UUIDs byte by byte, like bytes.Compare.
	slices.SortFunc(rows, func(a, b *ent.ReferrerReference) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return bytes.Compare(b.ReferredByID[:], a.ReferredByID[:])
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}
	if len(rows) == 0 {
		return rows, nil
	}

	// Load the referenced referrers of the page and their workflows in one query. The extra row
	// only tells that there is a next page, so it is not loaded.
	visible := rows[:min(len(rows), p.Limit)]
	ids := make([]uuid.UUID, 0, len(visible))
	for _, row := range visible {
		ids = append(ids, row.ReferredByID)
	}
	referenced, err := r.data.DB.Referrer.Query().Where(referrer.IDIn(ids...)).WithWorkflows(onlyLiveWorkflows).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load references: %w", err)
	}
	byID := make(map[uuid.UUID]*ent.Referrer, len(referenced))
	for _, ref := range referenced {
		byID[ref.ID] = ref
	}

	// A referrer deleted since the first query is not found, and its row keeps no referrer
	for _, row := range visible {
		row.Edges.ReferredBy = byID[row.ReferredByID]
	}

	return rows, nil
}

// referenceStoredInOrgs matches a reference stored in one of the given organizations, or with no
// organization, which means that it can belong to any of them.
func referenceStoredInOrgs(orgIDs []uuid.UUID) predicate.ReferrerReference {
	return referrerreference.Or(
		referrerreference.OrganizationIDIsNil(),
		referrerreference.OrganizationIDIn(orgIDs...),
	)
}

// isReferrerVisible reports whether the referrer, attached to the given projects of each organization,
// is visible in at least one allowed organization. Project visibility is evaluated per organization,
// like projectVisibilityPredicate: only the referrer's projects of an organization are compared with
// the visible projects of that same organization, so a project of another organization never makes
// the referrer visible, even if the visible list holds it.
func isReferrerVisible(projectsByOrg map[uuid.UUID][]uuid.UUID, allowedOrgs []uuid.UUID, visibleProjectsMap map[uuid.UUID][]uuid.UUID) bool {
	for oid, referrerProjects := range projectsByOrg {
		if !slices.Contains(allowedOrgs, oid) {
			// skip check in organizations where the user doesn't have access
			continue
		}
		if visibleProjects, ok := visibleProjectsMap[oid]; ok {
			// if entry is present, it means we need to apply RBAC
			// check if visible projects and the referrer projects of this organization match
			// by checking if any project is visible by the user
			for _, pid := range referrerProjects {
				if slices.Contains(visibleProjects, pid) {
					return true
				}
			}
		} else {
			// if entry is not found in the map, it means that RBAC is not needed for this org, we have finished
			return true
		}
	}

	return false
}

// hydrate the referrer with the following information:
// - workflowIDs: the list of associated workflows
// - orgIDs: the list of associated organizations
// - projectIDs: the list of associated projects
// It also returns the associated projects grouped by organization, for the visibility check.
func hydrateWorkflowsInfo(root *ent.Referrer, out *biz.StoredReferrer) map[uuid.UUID][]uuid.UUID {
	workflowIDs := make([]uuid.UUID, 0, len(root.Edges.Workflows))
	projectIDs := make(map[uuid.UUID]bool, 0)
	orgIDs := make([]uuid.UUID, 0)
	// a set per organization keeps the deduplication linear in the number of workflows
	projectSetsByOrg := make(map[uuid.UUID]map[uuid.UUID]struct{}, 0)
	for _, wf := range root.Edges.Workflows {
		workflowIDs = append(workflowIDs, wf.ID)
		projectSet, ok := projectSetsByOrg[wf.OrganizationID]
		if !ok {
			orgIDs = append(orgIDs, wf.OrganizationID)
			projectSet = make(map[uuid.UUID]struct{})
			projectSetsByOrg[wf.OrganizationID] = projectSet
		}
		projectSet[wf.ProjectID] = struct{}{}
		projectIDs[wf.ProjectID] = true
	}

	projectsByOrg := make(map[uuid.UUID][]uuid.UUID, len(projectSetsByOrg))
	for orgID, projectSet := range projectSetsByOrg {
		projectsByOrg[orgID] = maps.Keys(projectSet)
	}

	out.ProjectIDs = maps.Keys(projectIDs)
	out.WorkflowIDs = workflowIDs
	out.OrgIDs = orgIDs

	return projectsByOrg
}
