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
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflowrun"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data/ent/workflowrunevent"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
)

var workflowRunEventRepoTracer = otelx.Tracer("chainloop-controlplane", "data/workflowrunevent")

type WorkflowRunEventRepo struct {
	data *Data
	log  *log.Helper
}

func NewWorkflowRunEventRepo(data *Data, logger log.Logger) biz.WorkflowRunEventRepo {
	return &WorkflowRunEventRepo{data: data, log: log.NewHelper(logger)}
}

func (r *WorkflowRunEventRepo) Create(ctx context.Context, event *biz.WorkflowRunEvent, maxEvents int) (*biz.WorkflowRunEvent, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventRepoTracer, "WorkflowRunEventRepo.Create")
	defer span.End()

	var created *ent.WorkflowRunEvent
	err := WithTx(ctx, r.data.DB, func(tx *ent.Tx) error {
		// Lock the run, so that no event lands after the closing event
		run, err := tx.WorkflowRun.Query().Where(workflowrun.ID(event.WorkflowRunID)).Select(workflowrun.FieldState).ForUpdate().Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return biz.NewErrNotFound("workflow run")
			}
			return fmt.Errorf("failed to find workflow run: %w", err)
		}

		if run.State != biz.WorkflowRunInitialized {
			return biz.NewErrFailedPreconditionStr("the workflow run is not in progress")
		}

		count, err := tx.WorkflowRunEvent.Query().Where(workflowrunevent.WorkflowRunID(event.WorkflowRunID)).Count(ctx)
		if err != nil {
			return fmt.Errorf("failed to count workflow run events: %w", err)
		}

		if count >= maxEvents {
			return biz.NewErrFailedPreconditionStr(fmt.Sprintf("the workflow run reached the limit of %d events", maxEvents))
		}

		created, err = createWorkflowRunEvent(ctx, tx.Client(), event)
		return err
	})
	if err != nil {
		return nil, err
	}

	return entWorkflowRunEventToBiz(created), nil
}

// createWorkflowRunEvent inserts an event with the given client, which can be bound to a transaction
func createWorkflowRunEvent(ctx context.Context, client *ent.Client, event *biz.WorkflowRunEvent) (*ent.WorkflowRunEvent, error) {
	q := client.WorkflowRunEvent.Create().
		SetWorkflowRunID(event.WorkflowRunID).
		SetSource(event.Source).
		SetType(event.Type).
		SetKey(event.Key).
		SetStatus(event.Status).
		SetMessage(event.Message)

	if event.Attributes != nil {
		q.SetAttributes(event.Attributes)
	}

	ev, err := q.Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to store workflow run event: %w", err)
	}

	return ev, nil
}

func (r *WorkflowRunEventRepo) List(ctx context.Context, runID uuid.UUID, afterID *uuid.UUID) ([]*biz.WorkflowRunEvent, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventRepoTracer, "WorkflowRunEventRepo.List")
	defer span.End()

	q := r.data.DB.WorkflowRunEvent.Query().Where(workflowrunevent.WorkflowRunID(runID))

	if afterID != nil {
		// The reference event must belong to the same run
		after, err := r.data.DB.WorkflowRunEvent.Query().
			Where(workflowrunevent.ID(*afterID), workflowrunevent.WorkflowRunID(runID)).
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return []*biz.WorkflowRunEvent{}, nil
			}
			return nil, fmt.Errorf("failed to find workflow run event: %w", err)
		}

		// Newer than the reference event, with the ID as a tie breaker of the same time
		q = q.Where(func(s *sql.Selector) {
			s.Where(sql.Or(
				sql.GT(s.C(workflowrunevent.FieldCreatedAt), after.CreatedAt),
				sql.And(
					sql.EQ(s.C(workflowrunevent.FieldCreatedAt), after.CreatedAt),
					sql.GT(s.C(workflowrunevent.FieldID), after.ID),
				),
			))
		})
	}

	events, err := q.Order(ent.Asc(workflowrunevent.FieldCreatedAt), ent.Asc(workflowrunevent.FieldID)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list workflow run events: %w", err)
	}

	result := make([]*biz.WorkflowRunEvent, 0, len(events))
	for _, e := range events {
		result = append(result, entWorkflowRunEventToBiz(e))
	}

	return result, nil
}

func (r *WorkflowRunEventRepo) DeleteOlderThan(ctx context.Context, t time.Time, limit int) (int, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventRepoTracer, "WorkflowRunEventRepo.DeleteOlderThan")
	defer span.End()

	// One statement: delete a batch of the oldest rows that the created_at index finds
	n, err := r.data.DB.WorkflowRunEvent.Delete().Where(func(s *sql.Selector) {
		batch := sql.Select(workflowrunevent.FieldID).
			From(sql.Table(workflowrunevent.Table)).
			Where(sql.LT(workflowrunevent.FieldCreatedAt, t)).
			Limit(limit)
		s.Where(sql.In(s.C(workflowrunevent.FieldID), batch))
	}).Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to delete old workflow run events: %w", err)
	}

	return n, nil
}

func entWorkflowRunEventToBiz(e *ent.WorkflowRunEvent) *biz.WorkflowRunEvent {
	return &biz.WorkflowRunEvent{
		ID:            e.ID,
		WorkflowRunID: e.WorkflowRunID,
		CreatedAt:     toTimePtr(e.CreatedAt),
		Source:        e.Source,
		Type:          e.Type,
		Key:           e.Key,
		Status:        e.Status,
		Message:       e.Message,
		Attributes:    e.Attributes,
	}
}
