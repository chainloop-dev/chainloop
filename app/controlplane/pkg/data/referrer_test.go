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

package data

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/project"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/referrer"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// renderProjectPredicate returns the SQL the predicate contributes to a query together with its
// bind arguments, so the tests can assert on the shape of the filter and on the values it carries,
// not only on the rows it would match. Values are parameterised, so they never appear in the SQL.
func renderProjectPredicate(t *testing.T, p func(*sql.Selector)) (string, []string) {
	t.Helper()
	sel := sql.Dialect(dialect.Postgres).Select("id").From(sql.Table(project.Table))
	p(sel)
	q, args := sel.Query()
	bound := make([]string, 0, len(args))
	for _, a := range args {
		bound = append(bound, fmt.Sprintf("%v", a))
	}
	return q, bound
}

// boundOrganizations counts the values the organization IN list binds, or zero when the filter
// carries no such list. The pair list reads ("organization_id", "id") IN (...), so it cannot be
// mistaken for this one.
func boundOrganizations(query string) int {
	const list = `"projects"."organization_id" IN (`
	start := strings.Index(query, list)
	if start < 0 {
		return 0
	}
	rest := query[start+len(list):]
	end := strings.Index(rest, ")")
	if end < 0 {
		return 0
	}

	return strings.Count(rest[:end], "$")
}

func TestProjectVisibilityPredicate(t *testing.T) {
	orgs := make([]uuid.UUID, 0, 23)
	for i := 0; i < 23; i++ {
		orgs = append(orgs, uuid.New())
	}
	projA, projB := uuid.New(), uuid.New()

	testCases := []struct {
		name string
		// input
		orgIDs   []uuid.UUID
		rbac     map[uuid.UUID][]uuid.UUID
		wantNil  bool
		wantOrgs int // number of orgs expected in the organization IN list
		// the filter must stay a constant size however many orgs the caller belongs to
		wantExistsSubqueries int
		wantPairs            bool // the restricted branch matches (org, project) pairs
	}{
		{
			name:                 "no restrictions anywhere: a single organization IN list, no subquery",
			orgIDs:               orgs,
			rbac:                 map[uuid.UUID][]uuid.UUID{},
			wantOrgs:             23,
			wantExistsSubqueries: 0,
		},
		{
			name:                 "single organization behaves the same",
			orgIDs:               orgs[:1],
			rbac:                 map[uuid.UUID][]uuid.UUID{},
			wantOrgs:             1,
			wantExistsSubqueries: 0,
		},
		{
			name:                 "restricted everywhere: one pair list for every grant",
			orgIDs:               orgs[:2],
			rbac:                 map[uuid.UUID][]uuid.UUID{orgs[0]: {projA}, orgs[1]: {projB}},
			wantExistsSubqueries: 0,
			wantPairs:            true,
		},
		{
			name:                 "mixed: one organization list and one pair list",
			orgIDs:               orgs[:3],
			rbac:                 map[uuid.UUID][]uuid.UUID{orgs[0]: {projA}},
			wantOrgs:             2,
			wantExistsSubqueries: 0,
			wantPairs:            true,
		},
		{
			name:    "RBAC applies but nothing is visible: no predicate at all",
			orgIDs:  orgs[:2],
			rbac:    map[uuid.UUID][]uuid.UUID{orgs[0]: {}, orgs[1]: {}},
			wantNil: true,
		},
		{
			name:    "no organizations at all",
			orgIDs:  nil,
			rbac:    map[uuid.UUID][]uuid.UUID{},
			wantNil: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := projectVisibilityPredicate(tc.orgIDs, tc.rbac)
			if tc.wantNil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)

			query, args := renderProjectPredicate(t, got)
			// A condition per organization is the regression this guards against.
			assert.Equal(t, tc.wantExistsSubqueries, strings.Count(query, "EXISTS"),
				"the filter must not grow a subquery per organization: %s", query)

			// Every unrestricted organization has to land in that one list. Values are bound, so
			// the list is counted by its placeholders rather than read out of the SQL.
			assert.Equal(t, tc.wantOrgs, boundOrganizations(query),
				"organizations must be matched with a single IN list: %s", query)

			// Nothing else may be bound: one value per organization, and two per granted project.
			grantedValues := 0
			for _, projects := range tc.rbac {
				grantedValues += len(projects) * 2
			}
			assert.Len(t, args, tc.wantOrgs+grantedValues,
				"the filter binds one value per organization and a pair per grant: %s", query)
			if tc.wantPairs {
				assert.Contains(t, query, `("projects"."organization_id", "projects"."id") IN (`,
					"granted projects must be matched as (org, project) pairs: %s", query)
			}
		})
	}
}

// TestProjectVisibilityPredicateDoesNotCrossOrgs pins the property the pair matching exists for:
// a project granted to the caller in one org must not become visible because it sits in a
// different org the caller is also restricted in. Matching the org set and the project set
// independently would admit exactly that.
func TestProjectVisibilityPredicateDoesNotCrossOrgs(t *testing.T) {
	orgA, orgB := uuid.New(), uuid.New()
	grantedInA, grantedInB := uuid.New(), uuid.New()

	got := projectVisibilityPredicate(
		[]uuid.UUID{orgA, orgB},
		map[uuid.UUID][]uuid.UUID{orgA: {grantedInA}, orgB: {grantedInB}},
	)
	require.NotNil(t, got)
	query, args := renderProjectPredicate(t, got)

	assert.Contains(t, query, `("projects"."organization_id", "projects"."id") IN (`,
		"the grants are matched as pairs, not as two independent sets: %s", query)
	// Each project is bound next to the org it was granted in, and to no other.
	assert.Equal(t, []string{orgA.String(), grantedInA.String(), orgB.String(), grantedInB.String()}, args,
		"every grant must keep its own organization")
	assert.NotContains(t, query, `"projects"."id" IN (`,
		"a bare project list would match a granted project in any of the caller's restricted orgs: %s", query)
}

// TestProjectVisibilityPredicateSkipsOrgsWithoutGrants keeps the behaviour that a restricted org
// with nothing granted contributes nothing at all, rather than widening either branch.
func TestProjectVisibilityPredicateSkipsOrgsWithoutGrants(t *testing.T) {
	orgFull, orgEmpty, orgGranted := uuid.New(), uuid.New(), uuid.New()
	granted := uuid.New()

	got := projectVisibilityPredicate(
		[]uuid.UUID{orgFull, orgEmpty, orgGranted},
		map[uuid.UUID][]uuid.UUID{orgEmpty: {}, orgGranted: {granted}},
	)
	require.NotNil(t, got)
	query, args := renderProjectPredicate(t, got)

	assert.Contains(t, args, orgFull.String(), "the unrestricted org is matched")
	assert.Contains(t, args, orgGranted.String(), "the org holding a grant is matched")
	assert.NotContains(t, args, orgEmpty.String(), "an org with no grant is never named: %s", query)
}

// TestReferrerVisibleToOrgs pins the shape of the visibility filter. Ent's generated
// HasWorkflowsWith emits an uncorrelated `id IN (subquery)`, which makes the planner materialise
// every referrer in the caller's organizations before joining; correlating the subquery to the
// referrer row keeps it a lookup per candidate.
func TestReferrerVisibleToOrgs(t *testing.T) {
	orgs := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}

	sel := sql.Dialect(dialect.Postgres).Select("id").From(sql.Table(referrer.Table))
	referrerVisibleToOrgs(orgs)(sel)
	query, args := sel.Query()

	assert.Contains(t, query, "EXISTS", "the filter must be an EXISTS, not an IN over a materialised set: %s", query)
	assert.NotContains(t, query, `"referrers"."id" IN (SELECT`,
		"an uncorrelated IN is the shape this guards against: %s", query)
	// Correlated to the outer referrer row.
	assert.Contains(t, query, `"visible_rw"."referrer_id" = "referrers"."id"`,
		"the subquery must be correlated to the referrer being filtered: %s", query)
	// The organization is matched on the workflow's own column, not through a nested relation,
	// which the planner would flatten back into the uncorrelated form.
	assert.Contains(t, query, `"visible_wf"."organization_id" IN (`,
		"organizations must be matched directly on the workflow column: %s", query)
	assert.Contains(t, query, `"visible_wf"."deleted_at" IS NULL`, "deleted workflows never grant visibility")
	// This predicate binds the UUIDs directly rather than as strings.
	for _, o := range orgs {
		assert.Contains(t, args, any(o), "every allowed organization is bound into the filter")
	}
}

// TestIsReferrerVisible checks that project visibility is evaluated per organization: a project
// that is visible in one organization never makes a referrer visible in another organization.
func TestIsReferrerVisible(t *testing.T) {
	orgCurrent, orgOther := uuid.New(), uuid.New()
	projHidden, projVisible, projOtherOrg := uuid.New(), uuid.New(), uuid.New()

	testCases := []struct {
		name           string
		projectsByOrg  map[uuid.UUID][]uuid.UUID
		allowedOrgs    []uuid.UUID
		visibleByOrg   map[uuid.UUID][]uuid.UUID
		expectedResult bool
	}{
		{
			name:           "no RBAC in the allowed organization",
			projectsByOrg:  map[uuid.UUID][]uuid.UUID{orgCurrent: {projHidden}},
			allowedOrgs:    []uuid.UUID{orgCurrent},
			expectedResult: true,
		},
		{
			name:           "visible project in the allowed organization",
			projectsByOrg:  map[uuid.UUID][]uuid.UUID{orgCurrent: {projHidden, projVisible}},
			allowedOrgs:    []uuid.UUID{orgCurrent},
			visibleByOrg:   map[uuid.UUID][]uuid.UUID{orgCurrent: {projVisible}},
			expectedResult: true,
		},
		{
			name:           "no visible project in the allowed organization",
			projectsByOrg:  map[uuid.UUID][]uuid.UUID{orgCurrent: {projHidden}},
			allowedOrgs:    []uuid.UUID{orgCurrent},
			visibleByOrg:   map[uuid.UUID][]uuid.UUID{orgCurrent: {projVisible}},
			expectedResult: false,
		},
		{
			// The referrer is in a hidden project of the current organization and in a visible
			// project of another organization. The visible list of the current organization also
			// holds the project of the other organization, as a flat list of memberships does.
			name: "shared referrer: a project of another organization does not grant visibility",
			projectsByOrg: map[uuid.UUID][]uuid.UUID{
				orgCurrent: {projHidden},
				orgOther:   {projOtherOrg},
			},
			allowedOrgs:    []uuid.UUID{orgCurrent},
			visibleByOrg:   map[uuid.UUID][]uuid.UUID{orgCurrent: {projVisible, projOtherOrg}},
			expectedResult: false,
		},
		{
			name:           "referrer only in an organization that is not allowed",
			projectsByOrg:  map[uuid.UUID][]uuid.UUID{orgOther: {projOtherOrg}},
			allowedOrgs:    []uuid.UUID{orgCurrent},
			expectedResult: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedResult, isReferrerVisible(tc.projectsByOrg, tc.allowedOrgs, tc.visibleByOrg))
		})
	}
}

// referrerWithWorkflows returns a referrer attached to one workflow per project, plus a second
// workflow on each project, spread over the given organizations.
func referrerWithWorkflows(orgs []uuid.UUID, projectsPerOrg int) (*ent.Referrer, map[uuid.UUID][]uuid.UUID) {
	root := &ent.Referrer{}
	want := make(map[uuid.UUID][]uuid.UUID, len(orgs))
	for _, orgID := range orgs {
		for range projectsPerOrg {
			projectID := uuid.New()
			want[orgID] = append(want[orgID], projectID)
			// two workflows of the same project: the project must be listed once
			for range 2 {
				root.Edges.Workflows = append(root.Edges.Workflows, &ent.Workflow{ID: uuid.New(), OrganizationID: orgID, ProjectID: projectID})
			}
		}
	}

	return root, want
}

func TestHydrateWorkflowsInfo(t *testing.T) {
	testCases := []struct {
		name           string
		orgs           int
		projectsPerOrg int
	}{
		{name: "no workflows"},
		{name: "one project in one organization", orgs: 1, projectsPerOrg: 1},
		{name: "projects in several organizations", orgs: 3, projectsPerOrg: 4},
		{name: "many projects on one referrer", orgs: 2, projectsPerOrg: 2000},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			orgs := make([]uuid.UUID, 0, tc.orgs)
			for range tc.orgs {
				orgs = append(orgs, uuid.New())
			}
			root, want := referrerWithWorkflows(orgs, tc.projectsPerOrg)

			out := &biz.StoredReferrer{}
			got := hydrateWorkflowsInfo(root, out)

			require.Len(t, got, len(want))
			for orgID, projects := range want {
				assert.ElementsMatch(t, projects, got[orgID], "the projects of each organization are listed once, in their organization")
			}
			assert.Equal(t, orgs, out.OrgIDs)
			assert.Len(t, out.ProjectIDs, tc.orgs*tc.projectsPerOrg)
			assert.Len(t, out.WorkflowIDs, 2*tc.orgs*tc.projectsPerOrg)
		})
	}
}

func BenchmarkHydrateWorkflowsInfo(b *testing.B) {
	root, _ := referrerWithWorkflows([]uuid.UUID{uuid.New()}, 5000)
	for b.Loop() {
		hydrateWorkflowsInfo(root, &biz.StoredReferrer{})
	}
}

func TestHydrateWorkflowsInfoSkipsDeletedWorkflows(t *testing.T) {
	orgID, otherOrgID := uuid.New(), uuid.New()
	live := &ent.Workflow{ID: uuid.New(), OrganizationID: orgID, ProjectID: uuid.New()}
	deleted := &ent.Workflow{ID: uuid.New(), OrganizationID: otherOrgID, ProjectID: uuid.New(), DeletedAt: time.Now()}
	for _, tc := range []struct {
		name      string
		workflows []*ent.Workflow
		wantLive  bool
	}{
		{name: "deleted only", workflows: []*ent.Workflow{deleted}},
		{name: "deleted before live", workflows: []*ent.Workflow{deleted, live}, wantLive: true},
		{name: "deleted after live", workflows: []*ent.Workflow{live, deleted}, wantLive: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &ent.Referrer{Edges: ent.ReferrerEdges{Workflows: tc.workflows}}
			out := &biz.StoredReferrer{}
			got := hydrateWorkflowsInfo(root, out)
			assert.NotContains(t, got, otherOrgID, "deleted workflows must not contribute visibility")
			assert.NotContains(t, out.WorkflowIDs, deleted.ID)
			assert.NotContains(t, out.ProjectIDs, deleted.ProjectID)
			assert.NotContains(t, out.OrgIDs, otherOrgID)
			if tc.wantLive {
				assert.Equal(t, map[uuid.UUID][]uuid.UUID{orgID: {live.ProjectID}}, got)
				assert.Equal(t, []uuid.UUID{live.ID}, out.WorkflowIDs)
				assert.Equal(t, []uuid.UUID{live.ProjectID}, out.ProjectIDs)
				assert.Equal(t, []uuid.UUID{orgID}, out.OrgIDs)
			} else {
				assert.Empty(t, got)
				assert.Empty(t, out.WorkflowIDs)
				assert.Empty(t, out.ProjectIDs)
				assert.Empty(t, out.OrgIDs)
			}
		})
	}
}
