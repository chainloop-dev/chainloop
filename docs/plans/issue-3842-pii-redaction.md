---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3842
spec: docs/specs/issue-3842-pii-redaction.md
skill: br:eng-plan 1.72.1
---

<!--
AGENT INSTRUCTIONS. Keep this comment.

Build only the steps of one milestone, as one PR that cites the milestone and its requirements. Before you add anything that this plan does not name, stop and ask the human. A vague word such as "secure" means the baseline that the product already has.

When a step does not work, stop and tell the human. A change to a requirement or a decision goes in the spec, through br:eng-spec. Do not answer an open question by yourself.

After each change to this plan, run br:eng-ste100 on the changed prose and br:eng-plan --validate on the latest text, before you commit or push.
-->

# Plan issue-3842: Redaction of personal data

## Overview

### Today

Each new attestation stores the name and email of the author of the head commit. In a pull request or merge request, it also stores the logins of the author and the reviewers. The env var redaction setting does not hide them. Its custom mode also replaces the known identity list.

### After this plan

An organization admin turns on PII redaction. New attestations then store `[REDACTED]` for the known identity variables, the commit author, and each PR/MR login. A list of more env vars to redact adds to it, and it replaces the env var redaction modes. Organizations with the known identity mode move to PII redaction at the upgrade. A push from a CLI that does not redact fails, and the error names the fields.

### How

- The setting takes the path of the env var redaction setting: the update API, the organizations table, the `attestation init` response, and the attestation state. Thus the CLI knows the setting before it reads the commit.
- The `attestation init` response sends the known identity variables and the organization list as one resolved list. Thus an older CLI still redacts the variables.
- The `env_var_redaction` column keeps its name and stores only the list. Thus the change needs no new column for the list.
- The CLI replaces the commit author after it verifies the head commit at init. Thus the platform verification still uses the real commit.
- The PR info crafter replaces the logins with the content override that the AI session redaction uses. Then the crafter adds a marker annotation. Thus the stored digest and the policies use only the redacted content.
- The push check of env var redaction also reads the commit author from the signed statement and the marker from the material annotations. Thus an older CLI cannot store clear identities.

## Architecture and impact

**Behavior (flow, grouped by layer)**

```mermaid
flowchart LR
    subgraph CLI[CLI and crafter]
        Update[org update]:::changed
        State[attestation state]:::changed
        Crafter[crafter]:::changed
        Commit[git.head subject]:::changed
        PR[PR info material]:::changed
    end
    subgraph SVC[control plane service]
        OrgSvc[organization service]:::changed
        Init[init response]:::changed
    end
    subgraph BIZ[control plane biz]
        OrgUC[organization use case]:::changed
        Check[push redaction check]:::changed
    end
    subgraph DATA[control plane data]
        Org[(organizations table)]:::changed
    end
    Update -->|sends setting| OrgSvc
    OrgSvc -->|passes setting| OrgUC
    OrgUC -->|stores setting| Org
    Org -->|returns setting| Init
    Init -->|writes setting| State
    State -->|provides setting| Crafter
    Crafter -->|writes redacted author| Commit
    Crafter -->|writes redacted logins and marker| PR
    Commit -->|sends signed author| Check
    PR -->|sends annotations| Check
    Org -->|returns setting at push| Check
    classDef new fill:#d4f7d4,stroke:#2e7d32
    classDef changed fill:#fff4c2,stroke:#b8860b
```

Green: new. Yellow: changed. No color: unchanged.

**Data model**

```mermaid
erDiagram
    organizations {
        bool pii_redaction "new"
        jsonb env_var_redaction "now only the list of names"
    }
```

One new column with the default false. The same migration sets it for the rows with the known identity mode, and clears their env var setting. It changes the custom rows to their list of names, and clears the other rows.

| Impact on | What changes | Where |
|-----------|--------------|-------|
| Users | Admins get `--pii-redaction`, and `--redacted-env-var`, which an empty value clears, sets the list of more variables. `--env-var-redaction` goes away. Attestations with the setting show `[REDACTED]` in the `git.head` annotations and in the PR info material. | `app/cli/cmd/`, `pkg/attestation/crafter/` |
| Other parts of the product | Policies and the attestation views read the redacted `git.head` annotations and PR info material. A policy that compares the PR author and the reviewers cannot tell them apart. | `pkg/attestation/`, `app/controlplane/pkg/biz/` |
| Data and migrations | The organizations table gets `pii_redaction`, boolean, default false. The migration moves the known identity rows, and changes `env_var_redaction` to a list of names. | `app/controlplane/pkg/data/ent/` |
| Rollout | Deploy the control plane, then release the CLI. No change outside this repository. | `app/controlplane/`, `app/cli/` |
| Compatibility | The API replaces `EnvVarRedaction` with a list of names, with no deprecation period, because no API client other than the Chainloop CLI uses it. An older CLI fails at push only when PII redaction is on and the attestation has a commit author or a PR info material. This includes the organizations that the migration moves. An older CLI shows neither setting in `org describe`, and the control plane ignores its `--env-var-redaction` with no error. The release notes say so. | `app/controlplane/pkg/biz/` |
| Rollback | Turn the setting off. Before a code rollback, change `env_var_redaction` back to `{"mode": "custom", "env_vars": [...]}` or clear it, because the old code cannot read a list. The moved organizations lose env var redaction until an admin sets it again. Stored attestations keep `[REDACTED]`. | `app/controlplane/` |

## User-facing changes

### API

R-001, R-002, and R-003. `organization.proto` (update request), `response_messages.proto` (`OrgItem`, `EnvVarRedaction`), and `workflow_run.proto` (init response) in `app/controlplane/api/controlplane/v1/`:

```diff
 message OrganizationServiceUpdateRequest {
-  EnvVarRedaction env_var_redaction = 11;
+  reserved 11;
+  reserved "env_var_redaction";
+  optional bool pii_redaction = 12;
+  repeated string redacted_env_vars = 13;
+  // Set redacted_env_vars. An empty list clears it.
+  bool update_redacted_env_vars = 14;
 }

 message OrgItem {
-  EnvVarRedaction env_var_redaction = 13;
+  reserved 13;
+  reserved "env_var_redaction";
+  bool pii_redaction = 14;
+  repeated string redacted_env_vars = 15;
 }

-message EnvVarRedaction {
-  enum Type { TYPE_UNSPECIFIED = 0; TYPE_KNOWN_IDENTITY = 1; TYPE_CUSTOM = 2; }
-  Type type = 1;
-  repeated string env_vars = 2;
-}

     repeated string redacted_env_vars = 10;
+    bool pii_redaction = 11;
```

### CLI

R-001, R-002, and R-006. `chainloop org update`, `chainloop org describe`, and the push error:

```console
$ chainloop org update --name my-org --pii-redaction=true --redacted-env-var MY_OWNER
$ chainloop org describe
│ Organization │ my-org (role=owner)                 │
│              │ PII redaction: enabled              │
│              │ Redacted env vars: MY_OWNER         │
$ chainloop attestation push
ERR the commit author name, the commit author email, the PR info material "pr-metadata-12" must be redacted because of the organization PII redaction setting. Update the Chainloop CLI, or run the attestation again if the setting changed during the run
```

## Milestones

### M1: PII redaction, applied by the CLI and enforced at push

**Done when:** an admin turns the setting on. An attestation in a GitHub pull request then shows `[REDACTED]` for the identity variables, the commit author, and the PR/MR logins. `org describe` shows the setting. Known identity organizations show PII redaction after the upgrade. A push from an older CLI fails. Checked by the organization, crafter, PR info, and push tests. Reuse first rung 2: it extends the env var redaction path and check.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 06 · Let an admin turn PII redaction on, and move the known identity organizations (R-001, R-002, R-003)</strong></summary>

The env var redaction setting becomes a list of names. `Organization.EnvVarsToRedact` joins the known identity list and the organization list.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/organization.proto`, `response_messages.proto` | Add `pii_redaction`, replace `EnvVarRedaction` with the list, then `buf format -w` and `make api`. |
| `app/controlplane/pkg/data/ent/schema/organization.go` | Add the column, and change `env_var_redaction` to a list with the same column name, then `make generate` and `make migration_sync`. |
| `app/controlplane/pkg/data/ent/migrate/migrations/` | Add the `UPDATE` of the known identity rows and of the custom rows to the new migration, then `make migration_hash`. |
| `app/controlplane/pkg/biz/organization.go`, `pkg/data/organization.go` | Add `PIIRedaction`, `RedactedEnvVars`, and `EnvVarsToRedact`. Check the names with `envredaction.ValidateNames`, which replaces the modes. |
| `app/controlplane/internal/service/organization.go`, `context.go`, `attestation.go` | Map the fields. Delete `envvarredaction_test.go`. |
| `pkg/attestation/envredaction/envredaction.go`, `envredaction_test.go` | Replace `Mode` and `Names` with `ValidateNames`. |
| `app/controlplane/pkg/biz/organization_integration_test.go`, `redaction_test.go` | Add cases: on, off, list with PII, a new list, invalid names, clear, and no change. |

</details>

<details>
<summary><strong>02 / 06 · Add the `org update` flags, and show the settings in the details (R-001, R-002)</strong></summary>

The CLI sends each field only when the user gives the flag, as for `--skip-runner-env-vars`. The details always show PII redaction, as enabled or disabled, and show the list when it has names. `--redacted-env-var` replaces `--env-var-redaction`, as a list flag like `--policies-allowed-hostnames`. An empty value clears the list.

| File | Change |
|------|--------|
| `app/cli/cmd/organization_update.go`, `organization_describe.go` | Add `--pii-redaction`, replace `--env-var-redaction`, and add the details lines. |
| `app/cli/pkg/action/org_update.go`, `membership_list.go` | Send and read the fields. Delete `env_var_redaction.go`. |
| `app/cli/documentation/cli-reference.md` | Regenerate. |

</details>

<details>
<summary><strong>03 / 06 · Send the setting at init, and keep it in the attestation state (R-001, R-002)</strong></summary>

The init response sends `Organization.EnvVarsToRedact()` as `redacted_env_vars`, and `pii_redaction`. The crafter writes `pii_redaction` to the state, next to `redacted_env_vars`. Steps 04 and 05 read it there.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/workflow_run.proto`, `pkg/attestation/crafter/api/attestation/v1/crafting_state.proto` | Add the fields, then `buf format -w` and `make api`. |
| `app/controlplane/internal/service/attestation.go` | Fill the fields from the organization. |
| `app/cli/pkg/action/attestation_init.go`, `pkg/attestation/crafter/crafter.go` | Copy the value to `InitOpts` and to the state. |

</details>

<details>
<summary><strong>04 / 06 · Store `[REDACTED]` as the commit author, after the platform verifies the commit (R-004)</strong></summary>

In `initialCraftingState`, after `verifyCommitWithPlatform`, the crafter replaces the name, and the email when it is not empty, with `envredaction.RedactedValue`.

| File | Change |
|------|--------|
| `pkg/attestation/crafter/crafter.go` | Replace the author fields when the option is on. |
| `pkg/attestation/crafter/crafter_test.go` | Add cases: on and off. The hash stays. |

</details>

<details>
<summary><strong>05 / 06 · Store `[REDACTED]` for the PR/MR logins, and mark the material (R-005)</strong></summary>

`prinfo.RedactIdentities` rewrites only the author login (or the author string of schema 1.0 to 1.2) and each reviewer login. The PR info crafter stores the bytes with `withContentOverride`, returns them in `CraftResult.Content` for policies, and sets `AnnotationMaterialPIIRedacted`. With PII redaction off, `stageMaterial` drops a marker from a contract or a runtime annotation.

| File | Change |
|------|--------|
| `pkg/prinfo/redact.go` | Add `RedactIdentities`. |
| `pkg/attestation/crafter/api/attestation/v1/crafting_state.go` | Add the annotation key. |
| `pkg/attestation/crafter/materials/materials.go`, `chainloop_pr_info.go` | Add the option, redact, override the content, and set the annotation. |
| `pkg/attestation/crafter/crafter.go` | Fill the option from the state, and drop a marker that the crafter did not set. |
| `pkg/prinfo/redact_test.go`, `pkg/attestation/crafter/materials/chainloop_pr_info_test.go`, `pkg/attestation/crafter/crafter_test.go` | Add cases: object author and reviewers, string author, no identities, invalid types, on and off, and a runtime marker. |

</details>

<details>
<summary><strong>06 / 06 · Reject a push that does not obey the setting (R-006)</strong></summary>

Both callers decode the statement once, and `validatePredicate` gets it. `validatePIIRedaction` reads the authors with `chainloop.GitHeadAuthors`, and checks the marker of each `CHAINLOOP_PR_INFO` material. One error names them all.

| File | Change |
|------|--------|
| `pkg/attestation/renderer/chainloop/chainloop.go`, `v02.go` | Add `GitHeadAuthors` and `PredicateFromStatement`, and export the author keys. |
| `app/controlplane/pkg/biz/workflowrun.go` | Extract the statement, and add the check to `validatePredicate`. |
| `app/controlplane/pkg/biz/redaction_test.go`, `workflowrun_contract_integration_test.go` | Add cases: a clear name, a clear email, an unmarked material, all at once, and the redacted, empty, and off cases. |

</details>

Verify: `make -C app/controlplane test && make -C app/cli test && go test ./pkg/...`

## Open Questions

None.

## Skipped and risks

| Skipped step | Reason | Follow-up |
|--------------|--------|-----------|
| Names and emails in commit message trailers | Non-goal of the spec. | none |

Not checked: a manual end-to-end run in a real GitHub or GitLab pull request.

| Risk | Mitigation |
|------|------------|
| With an older CLI, a user can set the marker annotation by hand. Then the push passes. With PII redaction off, a new CLI drops a marker from a contract or a runtime annotation. | The spec accepts a forged marker (D-002). |
| Pipelines with an older CLI fail at push after the upgrade, in organizations that the migration moves. | The error tells the user to update the CLI. The release notes give the minimum CLI version and name the migration. |
