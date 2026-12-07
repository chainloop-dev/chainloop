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

package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// Organization holds the schema definition for the Organization entity.
type Organization struct {
	ent.Schema
}

// Fields of the Organization.
func (Organization) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).Unique(),
		field.String("name"),
		field.Time("created_at").
			Default(time.Now).
			Immutable().
			Annotations(&entsql.Annotation{
				Default: "CURRENT_TIMESTAMP",
			}),
		field.Time("updated_at").
			Default(time.Now).
			Annotations(&entsql.Annotation{
				Default: "CURRENT_TIMESTAMP",
			}),
		field.Time("deleted_at").Optional(),
		field.Bool("block_on_policy_violation").Default(false),
		// array of hostnames that are allowed to be used in the policies
		field.Strings("policies_allowed_hostnames").Optional(),
		// prevent workflows and projects from being created implicitly during attestation init
		field.Bool("prevent_implicit_workflow_creation").Default(false),
		// restrict_contract_creation_to_org_admins restricts contract creation (org-level and project-level) to only organization admins
		field.Bool("restrict_contract_creation_to_org_admins").Default(false),
		// api_token_inactivity_threshold_days is the number of days after which inactive API tokens are auto-revoked.
		// nil = disabled, any positive int = threshold in days
		field.Int("api_token_inactivity_threshold_days").Optional().Nillable(),
		// enable_ai_agent_collector enables automatic AI agent config collection during attestation init
		field.Bool("enable_ai_agent_collector").Default(false),
		// block_attestations_on_released_versions rejects new attestations pushed to project versions that are already released (prerelease == false)
		field.Bool("block_attestations_on_released_versions").Default(false),
		// skip_runner_env_vars opts out of storing the environment variables automatically
		// discovered by the CI runner in the attestation. The contract's env_allow_list is not affected.
		field.Bool("skip_runner_env_vars").Default(false),
		// redacted_env_vars are more env vars whose values are replaced with a placeholder in new
		// attestations, in addition to the ones of pii_redaction. Empty means none. The column keeps
		// its first name.
		field.Strings("redacted_env_vars").StorageKey("env_var_redaction").Optional(),
		// pii_redaction replaces personal data with a placeholder in new attestations: the env vars
		// that identify a person, the head commit author, and the PR/MR author and reviewer logins.
		field.Bool("pii_redaction").Default(false),
		// Suspended orgs are blocked from all operations.
		field.Bool("suspended").Default(false),
	}
}

// Edges of the Organization.
func (Organization) Edges() []ent.Edge {
	return []ent.Edge{
		// an org can have and belong to many users
		edge.To("memberships", Membership.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("workflow_contracts", WorkflowContract.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("workflows", Workflow.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("workflowruns", WorkflowRun.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("cas_backends", CASBackend.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("integrations", Integration.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("api_tokens", APIToken.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("projects", Project.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("groups", Group.Type).Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
	}
}

func (Organization) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name").Unique().Annotations(
			entsql.IndexWhere("deleted_at IS NULL"),
		),
	}
}
