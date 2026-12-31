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

package data_test

import (
	"context"
	"fmt"
	"io"
	"slices"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/casmapping"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/referrer"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/referrerreference"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflow"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"golang.org/x/sync/errgroup"
)

// These tests protect the storage of large attestations: one round trip to the database per
// material makes the request reach its timeout.
func TestBulkStoreIntegration(t *testing.T) {
	suite.Run(t, new(bulkStoreIntegrationTestSuite))
}

type bulkStoreIntegrationTestSuite struct {
	testhelpers.UseCasesEachTestSuite

	orgID, projectID, workflowID, backendID uuid.UUID
	spans                                   *tracetest.SpanRecorder
	referrers                               biz.ReferrerRepo
	mappings                                biz.CASMappingRepo
}

func (s *bulkStoreIntegrationTestSuite) SetupTest() {
	s.UseCasesEachTestSuite.SetupTest()
	ctx := context.Background()
	client := s.Data.DB

	s.orgID = client.Organization.Create().SetName("org").SaveX(ctx).ID
	wf, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "workflow", OrgID: s.orgID.String(), Project: "project"})
	s.Require().NoError(err)
	s.workflowID, s.projectID = wf.ID, wf.ProjectID
	s.backendID = client.CASBackend.Create().SetName("backend").SetLocation("location").SetProvider("OCI").
		SetSecretName("secret").SetMaxBlobSizeBytes(1).SetOrganizationID(s.orgID).SaveX(ctx).ID

	// The database driver makes one span per statement, and one per start and end of a transaction
	s.spans = tracetest.NewSpanRecorder()
	logger := log.NewStdLogger(io.Discard)
	traced, cleanup, err := data.NewData(testhelpers.NewDataConfig(testhelpers.NewConfData(s.DB, s.T())),
		sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.spans)), logger)
	s.Require().NoError(err)
	s.T().Cleanup(cleanup)
	s.referrers = data.NewReferrerRepo(traced, s.Repos.Workflow, logger)
	s.mappings = data.NewCASMappingRepo(traced, data.NewCASBackendRepo(traced, logger), logger)
}

func testDigest(prefix, n int) string {
	return fmt.Sprintf("sha256:%032d%032d", prefix, n)
}

// attestationReferrers returns an attestation and its materials, linked in both directions
func attestationReferrers(attestation int, materials []int) []*biz.Referrer {
	att := &biz.Referrer{Digest: testDigest(attestation, 0), Kind: biz.ReferrerAttestationType, Downloadable: true}
	res := append(make([]*biz.Referrer, 0, len(materials)+1), att)
	for _, n := range materials {
		material := &biz.Referrer{
			Digest: testDigest(0, n), Kind: "SARIF", Downloadable: true,
			References: []*biz.Referrer{{Digest: att.Digest, Kind: att.Kind}},
		}
		att.References = append(att.References, &biz.Referrer{Digest: material.Digest, Kind: material.Kind})
		res = append(res, material)
	}

	return res
}

func numbers(from, count int) []int {
	res := make([]int, 0, count)
	for n := from; n < from+count; n++ {
		res = append(res, n)
	}

	return res
}

func digestsOf(referrers []*biz.Referrer) []string {
	res := make([]string, 0, len(referrers))
	for _, r := range referrers {
		res = append(res, r.Digest)
	}

	return res
}

func (s *bulkStoreIntegrationTestSuite) countRoundTrips(fn func() error) int {
	s.spans.Reset()
	s.Require().NoError(fn())

	return len(s.spans.Ended())
}

func (s *bulkStoreIntegrationTestSuite) TestRoundTripsDoNotGrowWithMaterials() {
	ctx := context.Background()
	small := attestationReferrers(1, numbers(1000, 10))
	large := attestationReferrers(2, numbers(2000, 150))
	opts := &biz.CASMappingCreateOpts{ProjectID: &s.projectID}

	s.Run("referrers", func() {
		want := s.countRoundTrips(func() error { return s.referrers.Save(ctx, small, s.workflowID) })
		got := s.countRoundTrips(func() error { return s.referrers.Save(ctx, large, s.workflowID) })
		s.Positive(want)
		s.Equal(want, got)
	})

	s.Run("CAS mappings", func() {
		want := s.countRoundTrips(func() error { return s.mappings.CreateBulk(ctx, digestsOf(small), s.backendID, opts) })
		got := s.countRoundTrips(func() error { return s.mappings.CreateBulk(ctx, digestsOf(large), s.backendID, opts) })
		s.Positive(want)
		s.Equal(want, got)
	})
}

// More rows than one statement takes, so that the chunks are covered too
func (s *bulkStoreIntegrationTestSuite) TestMoreRowsThanOneChunk() {
	ctx := context.Background()
	const materials = 1200
	referrers := attestationReferrers(1, numbers(1, materials))

	s.Require().NoError(s.referrers.Save(ctx, referrers, s.workflowID))
	s.Equal(materials+1, s.Data.DB.Referrer.Query().Where(referrer.HasWorkflowsWith(workflow.ID(s.workflowID))).CountX(ctx))
	s.Equal(2*materials, s.Data.DB.ReferrerReference.Query().Where(referrerreference.OrganizationID(s.orgID)).CountX(ctx))

	s.Require().NoError(s.mappings.CreateBulk(ctx, digestsOf(referrers), s.backendID, nil))
	s.Equal(materials+1, s.Data.DB.CASMapping.Query().CountX(ctx))
}

func (s *bulkStoreIntegrationTestSuite) TestSaveKeepsExistingReferrers() {
	ctx := context.Background()
	s.Require().NoError(s.referrers.Save(ctx, attestationReferrers(1, numbers(1, 5)), s.workflowID))
	before := s.Data.DB.Referrer.Query().Where(referrer.Kind("SARIF")).Order(ent.Asc(referrer.FieldDigest)).AllX(ctx)

	// Another attestation shares the materials 3 to 5, lists one of them twice, and one of its
	// digests also exists with another kind
	other := attestationReferrers(2, numbers(3, 5))
	other = append(other, other[1], &biz.Referrer{Digest: testDigest(0, 3), Kind: "ARTIFACT"})
	s.Require().NoError(s.referrers.Save(ctx, other, s.workflowID))

	after := s.Data.DB.Referrer.Query().Where(referrer.Kind("SARIF")).Order(ent.Asc(referrer.FieldDigest)).AllX(ctx)
	s.Require().Len(after, 7)
	for i, want := range before {
		s.Equal(want.ID, after[i].ID)
		s.Equal(want.CreatedAt, after[i].CreatedAt)
	}

	// Material 3 references both attestations, and each reference has the creation time of its target
	edges := s.Data.DB.ReferrerReference.Query().Where(referrerreference.ReferrerID(after[2].ID)).WithReferredBy().AllX(ctx)
	s.Len(edges, 2)
	for _, e := range edges {
		s.Equal(biz.ReferrerAttestationType, e.Edges.ReferredBy.Kind)
		s.Equal(e.Edges.ReferredBy.CreatedAt, e.CreatedAt)
	}
}

// Attestations that share materials lock the same rows. Without a common order they deadlock.
func (s *bulkStoreIntegrationTestSuite) TestConcurrentSavesWithSharedMaterials() {
	var g errgroup.Group
	for i := range 20 {
		materials := numbers(1, 100)
		if i%2 == 0 {
			slices.Reverse(materials)
		}
		g.Go(func() error {
			return s.referrers.Save(context.Background(), attestationReferrers(i+1, materials), s.workflowID)
		})
	}

	s.Require().NoError(g.Wait())
	s.Equal(120, s.Data.DB.Referrer.Query().CountX(context.Background()))
}

func (s *bulkStoreIntegrationTestSuite) TestCreateBulkMappings() {
	ctx := context.Background()
	digests := []string{testDigest(0, 1), testDigest(0, 2), testDigest(0, 1)}
	foreignOrg := s.Data.DB.Organization.Create().SetName("foreign").SaveX(ctx)
	foreignProject := s.Data.DB.Project.Create().SetName("foreign").SetOrganizationID(foreignOrg.ID).SaveX(ctx)
	unknown := uuid.New()

	testCases := []struct {
		name      string
		digests   []string
		backendID uuid.UUID
		opts      *biz.CASMappingCreateOpts
	}{
		{name: "invalid digest", digests: []string{digests[0], "invalid"}, backendID: s.backendID},
		{name: "unknown backend", digests: digests, backendID: unknown},
		{name: "unknown workflow run", digests: digests, backendID: s.backendID, opts: &biz.CASMappingCreateOpts{WorkflowRunID: &unknown}},
		{name: "unknown project", digests: digests, backendID: s.backendID, opts: &biz.CASMappingCreateOpts{ProjectID: &unknown}},
		{name: "project of another organization", digests: digests, backendID: s.backendID, opts: &biz.CASMappingCreateOpts{ProjectID: &foreignProject.ID}},
		{name: "project and product at once", digests: digests, backendID: s.backendID, opts: &biz.CASMappingCreateOpts{ProjectID: &s.projectID, ProductID: &unknown}},
	}
	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.Require().Error(s.CASMapping.CreateBulk(ctx, tc.digests, tc.backendID.String(), tc.opts))
			s.Zero(s.Data.DB.CASMapping.Query().CountX(ctx))
		})
	}

	s.Run("creates one mapping per unique digest", func() {
		opts := &biz.CASMappingCreateOpts{ProjectID: &s.projectID}
		s.Require().NoError(s.CASMapping.CreateBulk(ctx, digests, s.backendID.String(), opts))
		got := s.Data.DB.CASMapping.Query().Order(ent.Asc(casmapping.FieldDigest)).AllX(ctx)
		s.Require().Len(got, 2)
		for i, m := range got {
			s.Equal(digests[i], m.Digest)
			s.Equal(s.orgID, m.OrganizationID)
			s.Equal(s.projectID, m.ProjectID)
		}
	})
}
