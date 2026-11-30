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
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflowrunevent"
	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
)

func TestWorkflowRunEventIntegration(t *testing.T) {
	suite.Run(t, new(workflowRunEventIntegrationTestSuite))
}

type workflowRunEventIntegrationTestSuite struct {
	testhelpers.UseCasesEachTestSuite
	orgID, workflowID, versionID uuid.UUID
}

func (s *workflowRunEventIntegrationTestSuite) SetupTest() {
	s.UseCasesEachTestSuite.SetupTest()
	ctx := context.Background()
	client := s.Data.DB

	s.orgID = client.Organization.Create().SetName("org").SaveX(ctx).ID
	contract := client.WorkflowContract.Create().SetName("contract").SetOrganizationID(s.orgID).SaveX(ctx)
	project := client.Project.Create().SetName("project").SetOrganizationID(s.orgID).SaveX(ctx)
	s.versionID = client.ProjectVersion.Create().SetProjectID(project.ID).SetVersion("v1").SaveX(ctx).ID
	s.workflowID = client.Workflow.Create().SetName("workflow").SetOrganizationID(s.orgID).
		SetProjectID(project.ID).SetContractID(contract.ID).SaveX(ctx).ID
}

// newRun creates a workflow run in progress
func (s *workflowRunEventIntegrationTestSuite) newRun() uuid.UUID {
	return s.Data.DB.WorkflowRun.Create().
		SetWorkflowID(s.workflowID).
		SetOrganizationID(s.orgID).
		SetVersionID(s.versionID).
		SetContractRevisionUsed(1).
		SetContractRevisionLatest(1).
		SaveX(context.Background()).ID
}

func materialEvent(runID uuid.UUID, name string, status biz.WorkflowRunEventStatus) *biz.WorkflowRunEvent {
	return &biz.WorkflowRunEvent{
		WorkflowRunID: runID,
		Source:        biz.WorkflowRunEventSourceCLI,
		Type:          biz.WorkflowRunEventTypeMaterial,
		Key:           "chainloop.material." + name,
		Status:        status,
		Attributes: &biz.WorkflowRunEventAttributes{
			Material: &biz.WorkflowRunEventMaterialAttributes{Name: name, MaterialType: "STRING"},
		},
	}
}

func (s *workflowRunEventIntegrationTestSuite) TestCreate() {
	ctx := context.Background()
	repo := s.Repos.WorkflowRunEvent

	testCases := []struct {
		name string
		// setup returns the run to write to
		setup     func() uuid.UUID
		maxEvents int
		wantErr   func(error) bool
	}{
		{
			name:      "run in progress",
			setup:     s.newRun,
			maxEvents: 10,
		},
		{
			name: "finished run is rejected",
			setup: func() uuid.UUID {
				id := s.newRun()
				s.Require().NoError(s.Repos.WorkflowRunRepo.MarkAsFinished(ctx, id, biz.WorkflowRunSuccess, "", nil))
				return id
			},
			maxEvents: 10,
			wantErr:   biz.IsErrFailedPrecondition,
		},
		{
			name: "expired run is rejected",
			setup: func() uuid.UUID {
				id := s.newRun()
				s.Require().NoError(s.Repos.WorkflowRunRepo.Expire(ctx, id))
				return id
			},
			maxEvents: 10,
			wantErr:   biz.IsErrFailedPrecondition,
		},
		{
			name: "limit reached",
			setup: func() uuid.UUID {
				id := s.newRun()
				for range 2 {
					_, err := repo.Create(ctx, materialEvent(id, "sbom", biz.WorkflowRunEventStatusSucceeded), 2)
					s.Require().NoError(err)
				}
				return id
			},
			maxEvents: 2,
			wantErr:   biz.IsErrFailedPrecondition,
		},
		{
			name:      "unknown run",
			setup:     uuid.New,
			maxEvents: 10,
			wantErr:   biz.IsNotFound,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			runID := tc.setup()
			got, err := repo.Create(ctx, materialEvent(runID, "image", biz.WorkflowRunEventStatusFailed), tc.maxEvents)
			if tc.wantErr != nil {
				s.Require().Error(err)
				s.True(tc.wantErr(err), "unexpected error: %v", err)
				return
			}

			s.Require().NoError(err)
			s.NotEqual(uuid.Nil, got.ID)
			s.NotNil(got.CreatedAt)
			s.Equal(runID, got.WorkflowRunID)
			s.Equal("chainloop.material.image", got.Key)
			s.Equal(biz.WorkflowRunEventStatusFailed, got.Status)
			s.Equal("image", got.Attributes.Material.Name)
		})
	}
}

func (s *workflowRunEventIntegrationTestSuite) TestList() {
	ctx := context.Background()
	repo := s.Repos.WorkflowRunEvent

	runID := s.newRun()
	ids := make([]uuid.UUID, 0, 3)
	for _, name := range []string{"a", "b", "c"} {
		ev, err := repo.Create(ctx, materialEvent(runID, name, biz.WorkflowRunEventStatusSucceeded), 10)
		s.Require().NoError(err)
		ids = append(ids, ev.ID)
	}

	otherRunID := s.newRun()
	otherEv, err := repo.Create(ctx, materialEvent(otherRunID, "x", biz.WorkflowRunEventStatusSucceeded), 10)
	s.Require().NoError(err)

	unknown := uuid.New()
	testCases := []struct {
		name    string
		runID   uuid.UUID
		afterID *uuid.UUID
		want    []uuid.UUID
	}{
		{name: "all events, oldest first", runID: runID, want: ids},
		{name: "after the first event", runID: runID, afterID: &ids[0], want: ids[1:]},
		{name: "after the last event", runID: runID, afterID: &ids[2], want: nil},
		{name: "after an event of another run", runID: runID, afterID: &otherEv.ID, want: nil},
		{name: "after an unknown event", runID: runID, afterID: &unknown, want: nil},
		{name: "run with no events", runID: s.newRun(), want: nil},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			got, err := repo.List(ctx, tc.runID, tc.afterID)
			s.Require().NoError(err)

			gotIDs := make([]uuid.UUID, 0, len(got))
			for _, e := range got {
				gotIDs = append(gotIDs, e.ID)
			}
			if tc.want == nil {
				s.Empty(gotIDs)
				return
			}
			s.Equal(tc.want, gotIDs)
		})
	}
}

func (s *workflowRunEventIntegrationTestSuite) TestRunDeleteCascades() {
	ctx := context.Background()
	runID := s.newRun()
	_, err := s.Repos.WorkflowRunEvent.Create(ctx, materialEvent(runID, "a", biz.WorkflowRunEventStatusSucceeded), 10)
	s.Require().NoError(err)

	s.Require().NoError(s.Data.DB.WorkflowRun.DeleteOneID(runID).Exec(ctx))

	n, err := s.Data.DB.WorkflowRunEvent.Query().Where(workflowrunevent.WorkflowRunID(runID)).Count(ctx)
	s.Require().NoError(err)
	s.Zero(n)
}

func (s *workflowRunEventIntegrationTestSuite) TestDeleteOlderThan() {
	ctx := context.Background()
	runID := s.newRun()
	now := time.Now()

	create := func(createdAt time.Time) uuid.UUID {
		return s.Data.DB.WorkflowRunEvent.Create().
			SetWorkflowRunID(runID).
			SetSource(biz.WorkflowRunEventSourceCLI).
			SetType(biz.WorkflowRunEventTypeMaterial).
			SetKey("chainloop.material.a").
			SetStatus(biz.WorkflowRunEventStatusSucceeded).
			SetCreatedAt(createdAt).
			SaveX(ctx).ID
	}

	for range 3 {
		create(now.Add(-100 * 24 * time.Hour))
	}
	recent := create(now.Add(-time.Hour))

	// batches of 2 delete the three old events
	n, err := s.Repos.WorkflowRunEvent.DeleteOlderThan(ctx, now.Add(-90*24*time.Hour), 2)
	s.Require().NoError(err)
	s.Equal(2, n)
	n, err = s.Repos.WorkflowRunEvent.DeleteOlderThan(ctx, now.Add(-90*24*time.Hour), 2)
	s.Require().NoError(err)
	s.Equal(1, n)

	left, err := s.Data.DB.WorkflowRunEvent.Query().IDs(ctx)
	s.Require().NoError(err)
	s.Equal([]uuid.UUID{recent}, left)

	// the run stays
	_, err = s.Data.DB.WorkflowRun.Get(ctx, runID)
	s.NoError(err)
}

// The run closes its timeline when it is stored, canceled, failed, or expired (R-006)
func (s *workflowRunEventIntegrationTestSuite) TestClosingEvent() {
	ctx := context.Background()
	runRepo := s.Repos.WorkflowRunRepo
	const digest = "sha256:deadbeef"
	policies := &biz.WorkflowRunPolicyResults{
		Policies:         &biz.WorkflowRunEventPolicyCounts{Evaluated: 2, Passed: 1, Violated: 1, ViolatedPolicies: []string{"gate"}},
		BlockingPolicies: []string{"gate"},
	}

	testCases := []struct {
		name        string
		finish      func(id uuid.UUID) error
		wantStatus  biz.WorkflowRunEventStatus
		wantMessage string
		wantAttrs   *biz.WorkflowRunEventAttestationAttributes
	}{
		{
			name: "store",
			finish: func(id uuid.UUID) error {
				if err := runRepo.SaveAttestationDigest(ctx, id, digest, false); err != nil {
					return err
				}
				return runRepo.MarkAsFinished(ctx, id, biz.WorkflowRunSuccess, "", policies)
			},
			wantStatus: biz.WorkflowRunEventStatusSucceeded,
			wantAttrs: &biz.WorkflowRunEventAttestationAttributes{
				AttestationDigest: digest, Policies: policies.Policies, BlockingPolicies: policies.BlockingPolicies,
			},
		},
		{
			name: "reset with cancellation",
			finish: func(id uuid.UUID) error {
				return runRepo.MarkAsFinished(ctx, id, biz.WorkflowRunCancelled, "user canceled", nil)
			},
			wantStatus:  biz.WorkflowRunEventStatusCanceled,
			wantMessage: "user canceled",
		},
		{
			name: "reset with failure",
			finish: func(id uuid.UUID) error {
				return runRepo.MarkAsFinished(ctx, id, biz.WorkflowRunError, "build failed", nil)
			},
			wantStatus:  biz.WorkflowRunEventStatusFailed,
			wantMessage: "build failed",
		},
		{
			name:        "expiry",
			finish:      func(id uuid.UUID) error { return runRepo.Expire(ctx, id) },
			wantStatus:  biz.WorkflowRunEventStatusFailed,
			wantMessage: "expired",
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			runID := s.newRun()
			_, err := s.Repos.WorkflowRunEvent.Create(ctx, materialEvent(runID, "a", biz.WorkflowRunEventStatusSucceeded), 10)
			s.Require().NoError(err)

			s.Require().NoError(tc.finish(runID))

			events, err := s.Repos.WorkflowRunEvent.List(ctx, runID, nil)
			s.Require().NoError(err)
			s.Require().Len(events, 2)

			last := events[len(events)-1]
			s.Equal(biz.WorkflowRunEventSourceControlPlane, last.Source)
			s.Equal(biz.WorkflowRunEventTypeAttestation, last.Type)
			s.Equal(biz.WorkflowRunEventKeyAttestation, last.Key)
			s.Equal(tc.wantStatus, last.Status)
			s.Equal(tc.wantMessage, last.Message)
			if tc.wantAttrs != nil {
				s.Require().NotNil(last.Attributes)
				s.Equal(tc.wantAttrs, last.Attributes.Attestation)
			} else {
				s.Nil(last.Attributes)
			}
		})
	}
}

// A run that a store finishes during the expiry sweep keeps its status and gets one closing event
func (s *workflowRunEventIntegrationTestSuite) TestExpireSkipsFinishedRun() {
	ctx := context.Background()
	runID := s.newRun()
	s.Require().NoError(s.Repos.WorkflowRunRepo.MarkAsFinished(ctx, runID, biz.WorkflowRunSuccess, "", nil))

	err := s.Repos.WorkflowRunRepo.Expire(ctx, runID)
	s.True(biz.IsErrFailedPrecondition(err), "the sweep skips a run that is no longer in progress, got %v", err)

	run, err := s.Data.DB.WorkflowRun.Get(ctx, runID)
	s.Require().NoError(err)
	s.Equal(biz.WorkflowRunSuccess, run.State)

	events, err := s.Repos.WorkflowRunEvent.List(ctx, runID, nil)
	s.Require().NoError(err)
	s.Require().Len(events, 1)
	s.Equal(biz.WorkflowRunEventStatusSucceeded, events[0].Status)
}
