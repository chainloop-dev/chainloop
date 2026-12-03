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
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
)

// WorkflowRun holds the schema definition for the WorkflowRun entity.
type WorkflowRun struct {
	ent.Schema
}

// Fields of the WorkflowRun.
func (WorkflowRun) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			Annotations(&entsql.Annotation{Default: "CURRENT_TIMESTAMP"}),
		field.Time("finished_at").Optional(),
		field.Enum("state").
			GoType(biz.WorkflowRunStatus("")).
			Default(string(biz.WorkflowRunInitialized)),
		field.Text("reason").Optional(),
		field.String("run_url").Optional(),
		field.String("runner_type").Optional(),
		field.JSON("attestation", &dsse.Envelope{}).Optional(),
		field.String("attestation_digest").Optional(),
		field.Bytes("attestation_state").Optional(),
		// The version of the contract that was used
		field.Int("contract_revision_used"),
		// The latest version of the contract that was available
		// at the time of the initialization of the run
		field.Int("contract_revision_latest"),
		// We have runs without data
		field.UUID("version_id", uuid.UUID{}),
		field.UUID("workflow_id", uuid.UUID{}).Immutable(),
		// Denormalized organization scope to make org-level list/aggregate queries
		// sargable without joining workflows. Immutable: a workflow run never
		// changes orgs (the parent workflow doesn't either). The migration
		// installs a BEFORE INSERT trigger that fills this from workflow_id so
		// the rolling-deploy window is safe; a second migration in the same
		// release drops the trigger once schema is enforced.
		field.UUID("organization_id", uuid.UUID{}).Immutable(),
		// Whether the run has policy violations (nullable for backward compatibility)
		field.Bool("has_policy_violations").Optional().Nillable(),
		// Canonical policy status summary — all fields nullable so pre-existing
		// rows (before this column set was introduced) remain valid and are
		// interpreted as NOT_APPLICABLE by the service layer.
		field.Enum("policy_status").
			Values("NOT_APPLICABLE", "PASSED", "SKIPPED", "WARNING", "BLOCKED", "BYPASSED").
			Optional().Nillable(),
		field.Int32("policy_evaluations_total").Optional().Nillable(),
		field.Int32("policy_evaluations_passed").Optional().Nillable(),
		field.Int32("policy_evaluations_skipped").Optional().Nillable(),
		field.Int32("policy_violations_count").Optional().Nillable(),
		field.Int32("policy_violations_suppressed").Optional().Nillable(),
		field.Bool("policy_has_gates").Optional().Nillable(),
		// The verified identity of the Chainloop sandbox that started the run, if any
		field.JSON("sandbox_identity", &biz.SandboxIdentity{}).Optional(),
	}
}

// Edges of the WorkflowRun.
func (WorkflowRun) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("workflow", Workflow.Type).Field("workflow_id").
			Ref("workflowruns").Required().Immutable().
			Unique(),
		edge.From("organization", Organization.Type).Field("organization_id").
			Ref("workflowruns").Required().Immutable().
			Unique(),
		edge.To("contract_version", WorkflowContractVersion.Type).Unique().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		// A WorkflowRun can have multiple CASBackends associated to it
		edge.To("cas_backends", CASBackend.Type),
		// not required since we have old data
		edge.From("version", ProjectVersion.Type).Field("version_id").Ref("runs").Unique().Required(),
		edge.To("attestation_bundle", Attestation.Type).Unique().Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		// Progress events of the run, deleted with the run
		edge.To("events", WorkflowRunEvent.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (WorkflowRun) Indexes() []ent.Index {
	return []ent.Index{
		// Workflow List
		index.Fields("created_at").Annotations(entsql.DescColumns("created_at")),
		index.Fields("workflow_id", "created_at").Annotations(entsql.DescColumns("created_at")),
		index.Fields("workflow_id", "state", "created_at").Annotations(entsql.DescColumns("created_at")),
		// Org-scoped list (used by WorkflowRunRepo.List). Replaces the planner's
		// EXISTS-vs-JOIN ambiguity with a single sargable range scan.
		index.Fields("organization_id", "created_at").Annotations(entsql.DescColumns("created_at")),
		// Expiration job
		index.Fields("state", "created_at"),
		// search and order by finish date
		index.Fields("state", "finished_at"),
		// Referrer
		index.Fields("attestation_digest"),
		index.Edges("workflow"),
		// Workflow run counts per project version
		index.Fields("version_id", "workflow_id"),
		// List filtering on canonical policy status
		index.Fields("policy_status"),
		// Partial index: most "gated" queries ask for true; NULL rows predate
		// the column, and false is the high-cardinality majority where a
		// seqscan is fine anyway.
		index.Fields("policy_has_gates").Annotations(entsql.IndexWhere("policy_has_gates = true")),
	}
}
