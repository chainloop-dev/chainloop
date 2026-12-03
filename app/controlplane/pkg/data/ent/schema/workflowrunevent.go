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

package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/google/uuid"
)

// WorkflowRunEvent holds the progress events of a workflow run.
// They are informational only and never part of the attestation.
type WorkflowRunEvent struct {
	ent.Schema
}

func (WorkflowRunEvent) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.UUID("workflow_run_id", uuid.UUID{}).Immutable(),
		// Set by the control plane when it receives the event
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			Annotations(&entsql.Annotation{Default: currentTimestamp}),
		field.Enum("source").GoType(biz.WorkflowRunEventSource("")).Immutable(),
		field.Enum("type").GoType(biz.WorkflowRunEventType("")).Immutable(),
		field.String("key").Immutable(),
		field.Enum("status").GoType(biz.WorkflowRunEventStatus("")).Immutable(),
		field.Text("message").Optional().Immutable(),
		field.JSON("attributes", &biz.WorkflowRunEventAttributes{}).Optional().Immutable(),
		// Progress of the step, for any event type
		field.JSON("progress", &biz.WorkflowRunEventProgress{}).Optional().Immutable(),
	}
}

func (WorkflowRunEvent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("workflow_run", WorkflowRun.Type).
			Field("workflow_run_id").
			Ref("events").
			Unique().Required().Immutable(),
	}
}

func (WorkflowRunEvent) Indexes() []ent.Index {
	return []ent.Index{
		// Events of a run, oldest first
		index.Fields("workflow_run_id", "created_at"),
	}
}
