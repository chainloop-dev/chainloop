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

package biz_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/pagination"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/credentials"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	"github.com/go-kratos/kratos/v2/log"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/uuid"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"golang.org/x/sync/errgroup"
)

func (s *referrerIntegrationTestSuite) TestExtractAndPersistsDependentAttestation() {
	envelope, attJSON := testEnvelope(s.T(), "testdata/attestations/with-dependent-attestation.json")
	h, _, err := v1.SHA256(bytes.NewReader(attJSON))
	require.NoError(s.T(), err)
	ctx := context.Background()

	var (
		wantReferrerAtt, _  = v1.NewHash("sha256:950c7b4c65447a3b86b6f769515005e7c44a67c8193bff790750eadf13207fbb")
		wantDependentAtt, _ = v1.NewHash("sha256:2dc17f7c933d20e06b49250a582a3d19bdfbadba9c4e5f3f856af6f261db79d4")
	)

	s.Run("creation fails because the dependent attestation doesn't exist yet", func() {
		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
		s.ErrorContains(err, "attestation material does not exist")
	})

	s.Run("if the dependent attestation exists we ingest it", func() {
		// We store the dependent attestation
		dependentAtt, _ := testEnvelope(s.T(), "testdata/attestations/dependent-attestation.json")
		err := s.Referrer.ExtractAndPersist(ctx, dependentAtt, wantDependentAtt, s.workflow1.ID.String())
		require.NoError(s.T(), err)

		err = s.Referrer.ExtractAndPersist(ctx, envelope, wantReferrerAtt, s.workflow1.ID.String())
		s.NoError(err)
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerAtt.String(), "ATTESTATION", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		// It has a commit and an attestation
		require.Len(s.T(), got.References, 2)
		digests := []string{got.References[0].Digest, got.References[1].Digest}
		s.Contains(digests, wantDependentAtt.String())
	})
}

func (s *referrerIntegrationTestSuite) TestExtractAndPersistsConcurrency() {
	envelope, attJSON := testEnvelope(s.T(), "testdata/attestations/with-git-subject.json")
	ctx := context.Background()
	h, _, err := v1.SHA256(bytes.NewReader(attJSON))
	require.NoError(s.T(), err)

	s.T().Run("and works with concurrency of the same thing", func(_ *testing.T) {
		var wg sync.WaitGroup
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
				s.NoError(err)
				err = s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow2.ID.String())
				s.NoError(err)
			}()
		}
		wg.Wait()

		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		s.Len(got.WorkflowIDs, 2)
		s.ElementsMatch([]uuid.UUID{s.workflow2.ID, s.workflow1.ID}, got.WorkflowIDs)
	})
}

// Attestations that share materials write the same rows, and the client chooses the order of the
// materials. The writes must not deadlock. Each round has new materials, to contend on the inserts too.
func (s *referrerIntegrationTestSuite) TestExtractAndPersistsConcurrencySharedMaterials() {
	ctx := context.Background()
	const rounds, attestations, materials = 5, 20, 300

	page, err := pagination.NewCursor("", attestations+1)
	s.Require().NoError(err)

	for round := range rounds {
		shared := digestRange(round*materials+1, materials)
		start := make(chan struct{})

		var g errgroup.Group
		for i := range attestations {
			ordered := slices.Clone(shared)
			if i%2 == 0 {
				slices.Reverse(ordered)
			}
			envelope, h := envelopeWithMaterials(s.T(), round*attestations+i+1, ordered)
			g.Go(func() error {
				<-start
				return s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
			})
		}
		close(start)
		s.Require().NoError(g.Wait())

		got, _, err := s.Referrer.GetFromRoot(ctx, shared[0], "SARIF", []uuid.UUID{s.org1UUID}, nil, page)
		s.Require().NoError(err)
		s.Len(got.References, attestations)
	}
}

func (s *referrerIntegrationTestSuite) TestExtractAndPersistsKeepsExistingReferrers() {
	ctx := context.Background()
	orgs := []uuid.UUID{s.org1UUID}

	envelope, h := envelopeWithMaterials(s.T(), 1, digestRange(1, 5))
	s.Require().NoError(s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String()))
	before, _, err := s.Referrer.GetFromRoot(ctx, testDigest(0, 3), "SARIF", orgs, nil, nil)
	s.Require().NoError(err)

	// Another attestation shares the materials 3 to 5 and lists one of them twice
	envelope, h = envelopeWithMaterials(s.T(), 2, append(digestRange(3, 5), testDigest(0, 3)))
	s.Require().NoError(s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String()))

	after, _, err := s.Referrer.GetFromRoot(ctx, testDigest(0, 3), "SARIF", orgs, nil, nil)
	s.Require().NoError(err)
	s.Equal(before.ID, after.ID)
	s.Equal(before.CreatedAt, after.CreatedAt)

	digests := make([]string, 0, len(after.References))
	for _, r := range after.References {
		digests = append(digests, r.Digest)
	}
	s.ElementsMatch([]string{testDigest(1, 0), testDigest(2, 0)}, digests)

	att, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "ATTESTATION", orgs, nil, nil)
	s.Require().NoError(err)
	s.Len(att.References, 5)
}

// More materials than one statement takes
func (s *referrerIntegrationTestSuite) TestExtractAndPersistsMoreMaterialsThanOneChunk() {
	ctx := context.Background()
	const materials = 1200

	envelope, h := envelopeWithMaterials(s.T(), 1, digestRange(1, materials))
	s.Require().NoError(s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String()))

	page, err := pagination.NewCursor("", materials+1)
	s.Require().NoError(err)
	got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "ATTESTATION", []uuid.UUID{s.org1UUID}, nil, page)
	s.Require().NoError(err)
	s.Len(got.References, materials)
}

// One round trip to the database per material makes a large attestation reach the request timeout
func (s *referrerIntegrationTestSuite) TestExtractAndPersistsRoundTrips() {
	ctx := context.Background()
	traced, spans := newTracedData(s.T(), s.DB)
	logger := log.NewStdLogger(io.Discard)
	uc, err := biz.NewReferrerUseCase(data.NewReferrerRepo(traced, s.Repos.Workflow, logger), s.Repos.Workflow, s.Membership, logger)
	s.Require().NoError(err)

	roundTrips := func(attestation int, materials []string) int {
		envelope, h := envelopeWithMaterials(s.T(), attestation, materials)
		spans.Reset()
		s.Require().NoError(uc.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String()))

		return len(spans.Ended())
	}

	want := roundTrips(1, digestRange(1000, 10))
	s.Positive(want)
	s.Equal(want, roundTrips(2, digestRange(2000, 150)))
}

// newTracedData connects to the test database with a recorder that gets one span per statement, and
// one per start and end of a transaction.
func newTracedData(t *testing.T, db *testhelpers.TestDatabase) (*data.Data, *tracetest.SpanRecorder) {
	t.Helper()

	spans := tracetest.NewSpanRecorder()
	traced, cleanup, err := data.NewData(testhelpers.NewDataConfig(testhelpers.NewConfData(db, t)),
		sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)), log.NewStdLogger(io.Discard))
	require.NoError(t, err)
	t.Cleanup(cleanup)

	return traced, spans
}

func testDigest(prefix, n int) string {
	return fmt.Sprintf("sha256:%032d%032d", prefix, n)
}

func digestRange(from, count int) []string {
	res := make([]string, 0, count)
	for n := from; n < from+count; n++ {
		res = append(res, testDigest(0, n))
	}

	return res
}

// envelopeWithMaterials returns an attestation with one SARIF material per digest
func envelopeWithMaterials(t *testing.T, attestation int, digests []string) (*dsse.Envelope, v1.Hash) {
	t.Helper()

	materials := make([]string, 0, len(digests))
	for i, d := range digests {
		materials = append(materials, fmt.Sprintf(`{"name": "report.sarif", "digest": {"sha256": %q}, "annotations": {
			"chainloop.material.name": "material-%d", "chainloop.material.type": "SARIF", "chainloop.material.cas": true}}`,
			strings.TrimPrefix(d, "sha256:"), i))
	}
	payload := fmt.Sprintf(`{"type": "https://in-toto.io/Statement/v1", "predicate_type": %q, "predicate": {"metadata": {}, "materials": [%s]}}`,
		chainloop.PredicateTypeV02, strings.Join(materials, ","))

	h, err := v1.NewHash(testDigest(attestation, 0))
	require.NoError(t, err)

	return &dsse.Envelope{PayloadType: "application/vnd.in-toto+json", Payload: base64.StdEncoding.EncodeToString([]byte(payload))}, h
}

func (s *referrerIntegrationTestSuite) TestExtractAndPersists() {
	// Load attestation
	envelope, envBytes := testEnvelope(s.T(), "testdata/attestations/with-git-subject.json")
	h, _, err := v1.SHA256(bytes.NewReader(envBytes))
	require.NoError(s.T(), err)

	wantReferrerAtt := &biz.Referrer{
		Digest:       h.String(),
		Kind:         "ATTESTATION",
		Downloadable: true,
	}

	wantReferrerCommit := &biz.Referrer{
		Digest: "sha1:78ac366c9e8a300d51808d581422ca61f7b5b721",
		Kind:   "GIT_HEAD_COMMIT",
	}

	wantReferrerSBOM := &biz.Referrer{
		Digest:       "sha256:16159bb881eb4ab7eb5d8afc5350b0feeed1e31c0a268e355e74f9ccbe885e0c",
		Kind:         "SBOM_CYCLONEDX_JSON",
		Downloadable: true,
	}

	wantReferrerArtifact := &biz.Referrer{
		Digest:       "sha256:385c4188b9c080499413f2e0fa0b3951ed107b5f0cb35c2f2b1f07a7be9a7512",
		Kind:         "ARTIFACT",
		Downloadable: true,
	}

	wantReferrerOpenVEX := &biz.Referrer{
		Digest:       "sha256:b4bd86d5855f94bcac0a92d3100ae7b85d050bd2e5fb9037a200e5f5f0b073a2",
		Kind:         "OPENVEX",
		Downloadable: true,
	}

	wantReferrerSarif := &biz.Referrer{
		Digest:       "sha256:c4a63494f9289dd9fd44f841efb4f5b52765c2de6332f2d86e5f6c0340b40a95",
		Kind:         "SARIF",
		Downloadable: true,
	}

	wantReferrerContainerImage := &biz.Referrer{
		Digest: "sha256:fbd9335f55d83d8aaf9ab1a539b0f2a87b444e8c54f34c9a1ca9d7df15605db4",
		Kind:   "CONTAINER_IMAGE",
	}

	ctx := context.Background()
	s.T().Run("creation fails if the workflow doesn't exist", func(t *testing.T) {
		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, uuid.NewString())
		s.True(biz.IsNotFound(err))
	})

	var prevStoredRef *biz.StoredReferrer
	s.T().Run("it can store properly the first time", func(t *testing.T) {
		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
		s.NoError(err)
		prevStoredRef, _, err = s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
	})

	s.T().Run("and it's idempotent", func(t *testing.T) {
		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
		s.NoError(err)
		ref, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		// Check it's the same referrer than previously retrieved, including timestamps
		s.Equal(prevStoredRef, ref)
	})

	s.T().Run("contains all the info", func(t *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerAtt.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		// parent i.e attestation
		s.Equal(wantReferrerAtt.Digest, got.Digest)
		s.Equal(wantReferrerAtt.Downloadable, got.Downloadable)
		s.Equal(wantReferrerAtt.Kind, got.Kind)
		// It has metadata
		s.Equal(map[string]string{
			"contractName":             "",
			"contractVersion":          "",
			"name":                     "test-new-types",
			"project":                  "test",
			"team":                     "my-team",
			"organization":             "my-org",
			"hasGatedPolicyViolations": "false",
			"hasPolicyViolations":      "false",
			"projectVersion":           "",
			"projectVersionPrerelease": "false",
		}, got.Metadata)
		// it has all the references
		require.Len(t, got.References, 6)

		wantRefs := []*biz.Referrer{
			wantReferrerArtifact, wantReferrerContainerImage, wantReferrerCommit, wantReferrerOpenVEX, wantReferrerSarif, wantReferrerSBOM,
		}
		for _, want := range wantRefs {
			found := false
			for _, gotR := range got.References {
				if gotR.Digest == want.Digest {
					s.Equal(want, gotR.Referrer)
					found = true
					break
				}
			}
			s.True(found, "expected referrer with digest %s not found", want.Digest)
		}
		s.Equal([]uuid.UUID{s.org1UUID}, got.OrgIDs)
		s.Equal([]uuid.UUID{s.workflow1.ID}, got.WorkflowIDs)
	})

	s.T().Run("can get sha1 digests too", func(t *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerCommit.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		s.Equal(wantReferrerCommit.Digest, got.Digest)
	})

	s.T().Run("is not found in another org", func(_ *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerAtt.Digest, "", []uuid.UUID{s.org2UUID}, nil, nil)
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})

	s.T().Run("but another workflow can be attached", func(t *testing.T) {
		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow2.ID.String())
		s.NoError(err)
		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		require.Len(t, got.OrgIDs, 2)
		s.Contains(got.OrgIDs, s.org1UUID)
		s.Contains(got.OrgIDs, s.org2UUID)

		// and it's idempotent (no new orgs added)
		err = s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow2.ID.String())
		s.NoError(err)
		got, _, err = s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		require.Len(t, got.OrgIDs, 2)
		s.ElementsMatch([]uuid.UUID{s.org2UUID, s.org1UUID}, got.OrgIDs)
		s.ElementsMatch([]uuid.UUID{s.workflow2.ID, s.workflow1.ID}, got.WorkflowIDs)
	})

	s.T().Run("and it is found in org2 once workflow2 attached it", func(t *testing.T) {
		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow2.ID.String())
		s.NoError(err)
		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org2UUID}, nil, nil)
		s.NoError(err)
		require.Len(t, got.OrgIDs, 2)
	})

	s.T().Run("subject materials are returned connected to the attestation", func(t *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerContainerImage.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		// parent i.e attestation
		s.Equal(wantReferrerContainerImage.Digest, got.Digest)
		s.Equal(wantReferrerContainerImage.Downloadable, got.Downloadable)
		s.Equal(wantReferrerContainerImage.Kind, got.Kind)
		// it's connected to the attestation
		require.Len(t, got.References, 1)
		s.Equal(wantReferrerAtt.Digest, got.References[0].Digest)
		s.Equal(wantReferrerAtt.Kind, got.References[0].Kind)
		s.Equal(wantReferrerAtt.Downloadable, got.References[0].Downloadable)
	})

	s.T().Run("non-subject materials also are connected to the attestation", func(t *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerSarif.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		require.Len(t, got.References, 1)
		s.Equal(wantReferrerAtt.Digest, got.References[0].Digest)
		s.Equal(wantReferrerAtt.Kind, got.References[0].Kind)
		s.Equal(wantReferrerAtt.Downloadable, got.References[0].Downloadable)
	})

	s.T().Run("or it does not exist", func(t *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})

	s.T().Run("it should NOT fail storing the attestation with the same material twice with different types", func(t *testing.T) {
		envelope, _ := testEnvelope(s.T(), "testdata/attestations/with-duplicated-sha.json")

		err := s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
		s.NoError(err)
	})

	s.T().Run("it should fail on retrieval if we have stored two referrers with same digest (for two different types)", func(t *testing.T) {
		envelope, attJSON := testEnvelope(s.T(), "testdata/attestations/same-digest-than-git-subject.json")
		h, _, err := v1.SHA256(bytes.NewReader(attJSON))
		require.NoError(s.T(), err)

		// storing will not fail since it's the a different artifact type
		err = s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
		s.NoError(err)

		// but retrieval should fail. In the future we will ask the user to provide the artifact type in these cases of ambiguity
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerSarif.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.Nil(got)
		s.ErrorContains(err, "present in 2 kinds")
	})

	s.T().Run("it should not fail on retrieval if we filter out by one kind", func(t *testing.T) {
		// but retrieval should fail. In the future we will ask the user to provide the artifact type in these cases of ambiguity
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerSarif.Digest, "SARIF", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		s.Equal(wantReferrerSarif.Digest, got.Digest)
		s.Equal(true, got.Downloadable)
		s.Equal("SARIF", got.Kind)

		got, _, err = s.Referrer.GetFromRoot(ctx, wantReferrerSarif.Digest, "ARTIFACT", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		s.Equal(wantReferrerSarif.Digest, got.Digest)
		s.Equal(true, got.Downloadable)
		s.Equal("ARTIFACT", got.Kind)
	})

	s.T().Run("now there should a container image pointing to two attestations", func(t *testing.T) {
		// but retrieval should fail. In the future we will ask the user to provide the artifact type in these cases of ambiguity
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerContainerImage.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		// it should be referenced by two attestations since it's subject of both
		require.Len(t, got.References, 2)
		gotDigests := []string{got.References[0].Digest, got.References[1].Digest}
		for _, ref := range got.References {
			s.Equal("ATTESTATION", ref.Kind)
		}
		s.Contains(gotDigests, "sha256:2e9bf8e13acd112eff355787b2b72eb8af4ee51fc22c7e65611939f2225e1dc5")
		s.Contains(gotDigests, "sha256:5f4d1baadaf3e439f769f11c7ba0c5f77dad27d00689144d1311b48e65818bbd")
	})

	s.T().Run("returns the associated workflow IDs", func(_ *testing.T) {
		got, _, err := s.Referrer.GetFromRoot(ctx, wantReferrerAtt.Digest, "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		s.ElementsMatch([]uuid.UUID{s.workflow2.ID, s.workflow1.ID}, got.WorkflowIDs)
	})
}

func (s *referrerIntegrationTestSuite) TestPagination() {
	// Load attestation — it has 6 references (ARTIFACT, CONTAINER_IMAGE, GIT_HEAD_COMMIT, OPENVEX, SARIF, SBOM_CYCLONEDX_JSON)
	envelope, envBytes := testEnvelope(s.T(), "testdata/attestations/with-git-subject.json")
	h, _, err := v1.SHA256(bytes.NewReader(envBytes))
	require.NoError(s.T(), err)
	ctx := context.Background()

	err = s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
	require.NoError(s.T(), err)

	tests := []struct {
		name           string
		limit          int
		cursor         string
		wantCount      int
		wantNextCursor bool
		description    string
	}{
		{
			name:           "nil pagination returns all references (no limit)",
			wantCount:      6,
			wantNextCursor: false,
			description:    "backward compat: nil pagination returns everything",
		},
		{
			name:           "limit larger than total returns all",
			limit:          100,
			wantCount:      6,
			wantNextCursor: false,
		},
		{
			name:           "limit equal to total returns all with no next cursor",
			limit:          6,
			wantCount:      6,
			wantNextCursor: false,
		},
		{
			name:           "limit less than total returns partial with next cursor",
			limit:          3,
			wantCount:      3,
			wantNextCursor: true,
		},
		{
			name:           "limit of 1 returns single reference with next cursor",
			limit:          1,
			wantCount:      1,
			wantNextCursor: true,
		},
	}

	for _, tc := range tests {
		s.T().Run(tc.name, func(t *testing.T) {
			var p *pagination.CursorOptions
			if tc.limit > 0 {
				p, err = pagination.NewCursor(tc.cursor, tc.limit)
				require.NoError(t, err)
			}

			got, nextCursor, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, p)
			require.NoError(t, err)
			require.Len(t, got.References, tc.wantCount)

			if tc.wantNextCursor {
				s.NotEmpty(nextCursor, "expected a next cursor")
			} else {
				s.Empty(nextCursor, "expected no next cursor")
			}
		})
	}

	// Test cursor traversal: page through all references one at a time
	s.T().Run("cursor traversal visits all references", func(t *testing.T) {
		var allDigests []string
		cursor := ""

		for i := 0; i < 10; i++ { // safety limit
			p, err := pagination.NewCursor(cursor, 1)
			require.NoError(t, err)

			got, nextCursor, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, p)
			require.NoError(t, err)
			require.Len(t, got.References, 1)

			allDigests = append(allDigests, got.References[0].Digest)

			if nextCursor == "" {
				break
			}
			cursor = nextCursor
		}

		// Should have traversed all 6 references
		s.Len(allDigests, 6)
		// All digests should be unique
		seen := make(map[string]bool)
		for _, d := range allDigests {
			s.False(seen[d], "duplicate digest found: %s", d)
			seen[d] = true
		}
	})
}

func (s *referrerIntegrationTestSuite) TestGetFromRootProjectVersionFilter() {
	// Load attestation and persist its referrers under workflow1 (project "test")
	envelope, envBytes := testEnvelope(s.T(), "testdata/attestations/with-git-subject.json")
	h, _, err := v1.SHA256(bytes.NewReader(envBytes))
	require.NoError(s.T(), err)
	ctx := context.Background()

	err = s.Referrer.ExtractAndPersist(ctx, envelope, h, s.workflow1.ID.String())
	require.NoError(s.T(), err)

	// The SBOM is one of the materials referenced by the attestation
	const sbomDigest = "sha256:16159bb881eb4ab7eb5d8afc5350b0feeed1e31c0a268e355e74f9ccbe885e0c"

	// Create a workflow run for project version "v1.0.0" on workflow1 and link the attestation digest to it
	contractVersion, err := s.WorkflowContract.Describe(ctx, s.org1.ID, s.workflow1.ContractID.String(), 0)
	require.NoError(s.T(), err)
	casBackend, err := s.CASBackend.CreateOrUpdate(ctx, s.org1.ID, "repo", "username", "pass", backendType, true)
	require.NoError(s.T(), err)
	run, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
		WorkflowID: s.workflow1.ID.String(), ContractRevision: contractVersion, CASBackendID: casBackend.ID,
		ProjectVersion: "v1.0.0",
	})
	require.NoError(s.T(), err)
	require.NoError(s.T(), s.Repos.WorkflowRunRepo.SaveAttestationDigest(ctx, run.ID, h.String(), false))

	s.Run("attestation root is returned when project+version match", func() {
		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("test", "v1.0.0"))
		s.NoError(err)
		s.Require().NotNil(got)
		s.Equal(h.String(), got.Digest)
		// children (materials) are still returned
		s.NotEmpty(got.References)
	})

	s.Run("attestation root is not found for a different version", func() {
		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("test", "v9.9.9"))
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})

	s.Run("attestation root is not found for a different project", func() {
		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("does-not-exist", "v1.0.0"))
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})

	s.Run("material root is returned when reachable from an in-version attestation", func() {
		got, _, err := s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("test", "v1.0.0"))
		s.NoError(err)
		s.Require().NotNil(got)
		s.Equal(sbomDigest, got.Digest)
		// its parent attestation (in version) is returned as a reference
		require.Len(s.T(), got.References, 1)
		s.Equal(h.String(), got.References[0].Digest)
	})

	s.Run("material root is not found for a different version", func() {
		got, _, err := s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("test", "v9.9.9"))
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})

	s.Run("without the filter the referrer is returned regardless of version", func() {
		got, _, err := s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil)
		s.NoError(err)
		s.Require().NotNil(got)
		s.Equal(h.String(), got.Digest)
	})

	s.Run("project_name alone returns the referrer across all versions of that project", func() {
		// A second run on workflow1 at v3.0.0 with a fresh attestation digest. With a project-only
		// filter, the SBOM must be reachable through either v1.0.0 (via h) or v3.0.0 (via newH).
		const newH = "sha256:" + "b" + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		runV3, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
			WorkflowID: s.workflow1.ID.String(), ContractRevision: contractVersion, CASBackendID: casBackend.ID,
			ProjectVersion: "v3.0.0",
		})
		require.NoError(s.T(), err)
		require.NoError(s.T(), s.Repos.WorkflowRunRepo.SaveAttestationDigest(ctx, runV3.ID, newH, false))

		// project_name only (empty version) → SBOM returned via its in-project attestation.
		got, _, err := s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("test", ""))
		s.NoError(err)
		s.Require().NotNil(got)
		s.Equal(sbomDigest, got.Digest)

		// Attestation root: returned when its digest belongs to any version of the project.
		got, _, err = s.Referrer.GetFromRoot(ctx, h.String(), "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("test", ""))
		s.NoError(err)
		s.Require().NotNil(got)
		s.Equal(h.String(), got.Digest)

		// Unknown project still NotFound.
		got, _, err = s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, nil, nil, biz.WithProjectScope("does-not-exist", ""))
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})

	s.Run("RBAC: project filter must respect the caller's visible projects", func() {
		// A second workflow in org1 under a different project. Persisting the same envelope on
		// it links the existing materials (including the SBOM) to that project too — so the
		// material is technically visible to the user via the original "test" project even when
		// the second project is not in their visible set.
		wfOther, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			Name: "wf-other", Team: "team", OrgID: s.org1.ID, Project: "other-proj",
		})
		require.NoError(s.T(), err)
		require.NoError(s.T(), s.Referrer.ExtractAndPersist(ctx, envelope, h, wfOther.ID.String()))

		// A v1.0.0 run on the second workflow whose attestation digest points at the same
		// attestation, so "other-proj" v1.0.0 contains h.
		contractOther, err := s.WorkflowContract.Describe(ctx, s.org1.ID, wfOther.ContractID.String(), 0)
		require.NoError(s.T(), err)
		runOther, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
			WorkflowID: wfOther.ID.String(), ContractRevision: contractOther, CASBackendID: casBackend.ID,
			ProjectVersion: "v1.0.0",
		})
		require.NoError(s.T(), err)
		require.NoError(s.T(), s.Repos.WorkflowRunRepo.SaveAttestationDigest(ctx, runOther.ID, h.String(), false))

		// RBAC: caller can see project "test" in org1 only — NOT "other-proj".
		rbac := map[biz.OrgID][]biz.ProjectID{s.org1UUID: {s.workflow1.ProjectID}}

		got, _, err := s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, rbac, nil, biz.WithProjectScope("other-proj", "v1.0.0"))
		s.True(biz.IsNotFound(err), "expected NotFound when filtering by a project the caller cannot see")
		s.Nil(got)

		// Sanity: with the visible project, the same material is returned scoped to its version,
		// proving the test setup is sound and the fix isn't over-blocking.
		got, _, err = s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, rbac, nil, biz.WithProjectScope("test", "v1.0.0"))
		s.NoError(err)
		s.Require().NotNil(got)
		s.Equal(sbomDigest, got.Digest)
	})

	s.Run("material root cannot bypass version scoping by supplying a cursor", func() {
		// A second project version whose run points to an unrelated attestation digest, so the
		// SBOM (only referenced by the v1.0.0 attestation) does not belong to it.
		run2, err := s.WorkflowRun.Create(ctx, &biz.WorkflowRunCreateOpts{
			WorkflowID: s.workflow1.ID.String(), ContractRevision: contractVersion, CASBackendID: casBackend.ID,
			ProjectVersion: "v2.0.0",
		})
		require.NoError(s.T(), err)
		require.NoError(s.T(), s.Repos.WorkflowRunRepo.SaveAttestationDigest(ctx, run2.ID, "sha256:"+strings.Repeat("a", 64), false))

		// Paging past the first page must not skip the membership check (regression for the
		// firstPage gate that allowed a cursor to bypass version scoping).
		cursor, err := pagination.NewCursor(pagination.EncodeCursor(time.Now(), uuid.New()), 10)
		require.NoError(s.T(), err)
		got, _, err := s.Referrer.GetFromRoot(ctx, sbomDigest, "", []uuid.UUID{s.org1UUID}, nil, cursor, biz.WithProjectScope("test", "v2.0.0"))
		s.True(biz.IsNotFound(err))
		s.Nil(got)
	})
}

type referrerIntegrationTestSuite struct {
	testhelpers.UseCasesEachTestSuite
	org1, org2           *biz.Organization
	workflow1, workflow2 *biz.Workflow
	org1UUID, org2UUID   uuid.UUID
	user, user2          *biz.User
	run                  *biz.WorkflowRun
}

func (s *referrerIntegrationTestSuite) SetupTest() {
	credsWriter := creds.NewReaderWriter(s.T())
	ctx := context.Background()
	credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, &credentials.OCIKeypair{Repo: "repo", Username: "username", Password: "pass"}).Return("stored-OCI-secret", nil)

	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(credsWriter))

	var err error
	s.org1, err = s.Organization.CreateWithRandomName(ctx)
	require.NoError(s.T(), err)
	s.org2, err = s.Organization.CreateWithRandomName(ctx)
	require.NoError(s.T(), err)

	s.org1UUID, err = uuid.Parse(s.org1.ID)
	require.NoError(s.T(), err)
	s.org2UUID, err = uuid.Parse(s.org2.ID)
	require.NoError(s.T(), err)

	s.workflow1, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "wf", Team: "team", OrgID: s.org1.ID, Project: "test"})
	require.NoError(s.T(), err)
	s.workflow2, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: "wf-from-org-2", Team: "team", OrgID: s.org2.ID, Project: "test"})
	require.NoError(s.T(), err)

	// user 1 has access to org 1 and 2
	s.user, err = s.User.UpsertByEmail(ctx, "user-1@test.com", nil)
	require.NoError(s.T(), err)
	_, err = s.Membership.Create(ctx, s.org1.ID, s.user.ID)
	require.NoError(s.T(), err)
	_, err = s.Membership.Create(ctx, s.org2.ID, s.user.ID, biz.WithCurrentMembership())
	require.NoError(s.T(), err)

	// user 2 has access to only org 2
	s.user2, err = s.User.UpsertByEmail(ctx, "user-2@test.com", nil)
	require.NoError(s.T(), err)
	_, err = s.Membership.Create(ctx, s.org2.ID, s.user2.ID, biz.WithCurrentMembership())
	require.NoError(s.T(), err)

	// Find contract revision
	contractVersion, err := s.WorkflowContract.Describe(ctx, s.org1.ID, s.workflow1.ContractID.String(), 0)
	require.NoError(s.T(), err)

	casBackend, err := s.CASBackend.CreateOrUpdate(ctx, s.org1.ID, "repo", "username", "pass", backendType, true)
	require.NoError(s.T(), err)

	s.run, err = s.WorkflowRun.Create(ctx,
		&biz.WorkflowRunCreateOpts{
			WorkflowID: s.workflow1.ID.String(), ContractRevision: contractVersion, CASBackendID: casBackend.ID,
		})

	require.NoError(s.T(), err)
}

func TestReferrerIntegration(t *testing.T) {
	suite.Run(t, new(referrerIntegrationTestSuite))
}

// Project visibility is not an optional filter: a member restricted to a subset of an
// organization's projects must not reach a referrer outside them, and a grant naming one
// organization must not reach a project living in another.
func (s *referrerIntegrationTestSuite) TestGetFromRootProjectVisibility() {
	ctx := context.Background()
	envelope, envBytes := testEnvelope(s.T(), "testdata/attestations/with-git-subject.json")
	attDigest, _, err := v1.SHA256(bytes.NewReader(envBytes))
	require.NoError(s.T(), err)
	require.NoError(s.T(), s.Referrer.ExtractAndPersist(ctx, envelope, attDigest, s.workflow1.ID.String()))
	digest := attDigest.String()

	s.Run("a caller granted the project reaches it", func() {
		granted := map[biz.OrgID][]biz.ProjectID{s.org1UUID: {s.workflow1.ProjectID}}
		got, _, err := s.Referrer.GetFromRoot(ctx, digest, "", []uuid.UUID{s.org1UUID}, granted, nil)
		s.NoError(err)
		s.Equal(digest, got.Digest)
	})

	s.Run("a caller restricted to no project in the organization does not", func() {
		noProjects := map[biz.OrgID][]biz.ProjectID{s.org1UUID: {}}
		_, _, err := s.Referrer.GetFromRoot(ctx, digest, "", []uuid.UUID{s.org1UUID}, noProjects, nil)
		s.Error(err)
	})

	s.Run("a grant recorded against another organization does not", func() {
		crossOrg := map[biz.OrgID][]biz.ProjectID{
			s.org1UUID: {},                      // restricted here, nothing granted
			s.org2UUID: {s.workflow1.ProjectID}, // granted here, but the project lives in org1
		}
		_, _, err := s.Referrer.GetFromRoot(ctx, digest, "", []uuid.UUID{s.org1UUID, s.org2UUID}, crossOrg, nil)
		s.Error(err)
	})

	s.Run("a referrer shared with a visible project of another organization does not", func() {
		// The same attestation is also attached to a project in org2
		require.NoError(s.T(), s.Referrer.ExtractAndPersist(ctx, envelope, attDigest, s.workflow2.ID.String()))
		// The visible list for org1 holds only the org2 project, as a flat list of the
		// memberships of a user in several organizations does. The org1 project stays hidden.
		polluted := map[biz.OrgID][]biz.ProjectID{s.org1UUID: {s.workflow2.ProjectID}}
		_, _, err := s.Referrer.GetFromRoot(ctx, digest, "", []uuid.UUID{s.org1UUID}, polluted, nil)
		s.Error(err)

		// In org2, the same project grants visibility
		granted := map[biz.OrgID][]biz.ProjectID{s.org2UUID: {s.workflow2.ProjectID}}
		got, _, err := s.Referrer.GetFromRoot(ctx, digest, "", []uuid.UUID{s.org2UUID}, granted, nil)
		s.Require().NoError(err)
		s.Equal(digest, got.Digest)
	})
}

// A user discovers only in the given organization, and only with the project visibility
// that the user has in that organization: a visible project in another organization must
// not make a referrer of the given organization visible.
func (s *referrerIntegrationTestSuite) TestGetFromRootUserSingleOrg() {
	ctx := context.Background()
	envelope, envBytes := testEnvelope(s.T(), "testdata/attestations/with-git-subject.json")
	attDigest, _, err := v1.SHA256(bytes.NewReader(envBytes))
	require.NoError(s.T(), err)
	// The same attestation lives in a project of org1 and in a project of org2
	require.NoError(s.T(), s.Referrer.ExtractAndPersist(ctx, envelope, attDigest, s.workflow1.ID.String()))
	require.NoError(s.T(), s.Referrer.ExtractAndPersist(ctx, envelope, attDigest, s.workflow2.ID.String()))
	digest := attDigest.String()

	// A member with RBAC in both organizations who sees only the org2 project
	rbacUser, err := s.User.UpsertByEmail(ctx, "rbac-user@test.com", nil)
	require.NoError(s.T(), err)
	_, err = s.Membership.Create(ctx, s.org1.ID, rbacUser.ID, biz.WithMembershipRole(authz.RoleOrgMember))
	require.NoError(s.T(), err)
	_, err = s.Membership.Create(ctx, s.org2.ID, rbacUser.ID, biz.WithMembershipRole(authz.RoleOrgMember), biz.WithCurrentMembership())
	require.NoError(s.T(), err)
	require.NoError(s.T(), s.Membership.SetProjectOwner(ctx, s.org2UUID, s.workflow2.ProjectID, uuid.MustParse(rbacUser.ID)))

	testCases := []struct {
		name      string
		userID    string
		orgID     uuid.UUID
		wantFound bool
	}{
		{
			name:      "a member of the organization",
			userID:    s.user.ID,
			orgID:     s.org1UUID,
			wantFound: true,
		},
		{
			// The org middleware rejects a non-member before discovery, as for any other
			// operation. Only an instance admin gets here, and sees the whole organization.
			name:      "an organization without a membership of the user",
			userID:    s.user2.ID,
			orgID:     s.org1UUID,
			wantFound: true,
		},
		{
			name:      "a visible project in the organization",
			userID:    rbacUser.ID,
			orgID:     s.org2UUID,
			wantFound: true,
		},
		{
			name:   "a visible project in another organization does not make it visible",
			userID: rbacUser.ID,
			orgID:  s.org1UUID,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			got, _, err := s.Referrer.GetFromRootUser(ctx, digest, "", tc.userID, tc.orgID, nil)
			if !tc.wantFound {
				s.True(biz.IsNotFound(err), "expected not found, got %v", err)
				s.Nil(got)
				return
			}

			s.Require().NoError(err)
			s.Equal(digest, got.Digest)
		})
	}
}
