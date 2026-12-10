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

An organization admin turns on PII redaction. New attestations then store `[REDACTED]` for the known identity variables and the commit author. They store a numbered placeholder, `[REDACTED-0]` and the next numbers, for each PR/MR login of a person. Bot logins stay. A list of more env vars to redact adds to it, and it replaces the env var redaction modes. Organizations with the known identity mode move to PII redaction at the upgrade. Some CLIs do not redact the commit author or the PR/MR logins. The control plane stores a push from such a CLI, and logs a warning that names the fields. A later release rejects such a push. Each workflow run of an organization with PII redaction keeps a hash of the commit author email, outside the attestation, for the usage count.

### How

- The setting takes the path of the env var redaction setting: the update API, the organizations table, the `attestation init` response, and the attestation state. Thus the CLI knows the setting before it reads the commit.
- The `attestation init` response sends the known identity variables and the organization list as one resolved list. Thus an older CLI still redacts the variables.
- The `env_var_redaction` column keeps its name and stores only the list. Thus the change needs no new column for the list.
- The CLI replaces the commit author after it verifies the head commit at init. Thus the platform verification still uses the real commit.
- The PR info crafter replaces the logins of people with numbered placeholders, with the content override that the AI session redaction uses. Then the crafter adds a marker annotation. Thus the stored digest and the policies use only the redacted content.
- The push check of env var redaction also reads the commit author from the signed statement and the marker from the material annotations. In this release, the check logs a warning for these values and does not reject the push. Thus the pipelines of the moved organizations continue to work until they update the CLI.
- The CLI hashes the commit author email before it replaces the author, and keeps the hash in the crafting state, outside the attestation. The push request sends it, and the control plane hashes it again with the organization ID into a new workflow run column. Thus the email does not leave the runner, and the value can be deleted.

## Architecture and impact

**Behavior: the setting path (flow, grouped by layer)**

```mermaid
flowchart LR
    subgraph CLI[CLI and crafter]
        Update[org update]:::changed
        State[attestation state]:::changed
        Crafter[crafter]:::changed
    end
    subgraph SVC[control plane service]
        OrgSvc[organization service]:::changed
        Init[init response]:::changed
    end
    subgraph BIZ[control plane biz]
        OrgUC[organization use case]:::changed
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
    classDef new fill:#d4f7d4,stroke:#2e7d32
    classDef changed fill:#fff4c2,stroke:#b8860b
```

How does the CLI learn the setting? The admin stores it in the organizations table, and the `attestation init` response writes it to the attestation state, where the crafter reads it.

Green: new. Yellow: changed. No color: unchanged.

**Behavior: the push path (flow, grouped by layer)**

```mermaid
flowchart LR
    subgraph CLI[CLI and crafter]
        Crafter[crafter]:::changed
        Commit[git.head subject]:::changed
        PR[PR info material]:::changed
        State[attestation state]:::changed
        Push[attestation push]:::changed
    end
    subgraph BIZ[control plane biz]
        Check[push redaction check]:::changed
        Save[save attestation]:::changed
    end
    subgraph DATA[control plane data]
        Org[(organizations table)]:::changed
        Run[(workflow runs table)]:::changed
    end
    Crafter -->|writes redacted author| Commit
    Crafter -->|writes placeholders and marker| PR
    Crafter -->|writes email hash| State
    State -->|provides email hash| Push
    Commit -->|sends signed author| Check
    PR -->|sends annotations| Check
    Org -->|returns setting at push| Check
    Push -->|sends email hash| Save
    Org -->|returns setting at push| Save
    Save -->|stores org hash| Run
    classDef new fill:#d4f7d4,stroke:#2e7d32
    classDef changed fill:#fff4c2,stroke:#b8860b
```

What does a push send and store? The signed attestation has only placeholders. The email hash goes next to it, and the control plane stores the organization hash on the workflow run.

Green: new. Yellow: changed. No color: unchanged.

Components:

- Crafter: reads the setting, redacts the commit author and the PR/MR logins, and hashes the email.
- Attestation state: keeps the setting and the email hash until the push.
- Push redaction check: rejects a redacted variable in clear. It logs a warning for a commit author in clear or a PR info material with no marker.
- Save attestation: stores the attestation, and the organization hash when the setting is on.
- Workflow runs table: keeps `commit_author_hash` for the usage count.

**Data model**

```mermaid
erDiagram
    organizations ||--o{ workflow_runs : has
    organizations {
        bool pii_redaction "new"
        jsonb env_var_redaction "now only the list of names"
    }
    workflow_runs {
        string commit_author_hash "new, nullable"
    }
```

`commit_author_hash` is empty unless PII redaction is on and the commit has an author email. It needs no backfill. The `UPDATE` statements touch only the organizations table. `pii_redaction` has the default false. The same migration sets it for the rows with the known identity mode, and clears their env var setting. It changes the custom rows to their list of names, and clears the other rows.

| Impact on | What changes | Where |
|-----------|--------------|-------|
| Users | Admins get `--pii-redaction`, and `--redacted-env-var`, which an empty value clears, sets the list of more variables. `--env-var-redaction` goes away. Attestations with the setting show `[REDACTED]` in the `git.head` annotations, and `[REDACTED-n]` for the logins of people in the PR info material. | `app/cli/cmd/`, `pkg/attestation/crafter/` |
| Other parts of the product | Policies and the attestation views read the redacted `git.head` annotations and PR info material. `pr-min-approvals`, `pr-bot-author-allowed`, and `ai-agent-present-pr-info` still work. A policy cannot match a person across PRs. The platform UI sets env var redaction with the modes, and must change to the new fields. The regenerated frontend types change too. | `pkg/attestation/`, `app/controlplane/pkg/biz/`, `app/controlplane/api/gen/frontend/controlplane/v1/` |
| Data and migrations | The organizations table gets `pii_redaction`, boolean, default false. The migration moves the known identity rows, and changes `env_var_redaction` to a list of names. The workflow runs table gets `commit_author_hash`, nullable text, with no backfill. | `app/controlplane/pkg/data/ent/` |
| Rollout | Deploy the control plane with the platform UI change, then release the CLI. A later release makes the commit author and PR info check reject the push, after the warnings stop for the moved organizations. The usage count outside this repository reads `WorkflowRun.CommitAuthorHash` in a follow-up. Until then, it counts one commit author for each organization that uses a CLI that redacts. | `app/controlplane/`, `app/cli/` |
| Compatibility | The API replaces `EnvVarRedaction` with a list of names, with no deprecation period, because the Chainloop CLI and the platform UI are its only API clients. An older CLI does not redact the commit author or the PR/MR logins. With PII redaction on, the control plane stores its attestation and logs a warning. This includes the organizations that the migration moves. That attestation has the email in clear and no hash, as today. One exception: with remote state, a new CLI runs init and an older CLI runs push. The author is then redacted, but the push sends no hash. An older CLI shows neither setting in `org describe`, and the control plane ignores its `--env-var-redaction` with no error. The release notes say so. | `app/controlplane/pkg/biz/` |
| Rollback | Turn the setting off. Before a code rollback, change `env_var_redaction` back to `{"mode": "custom", "env_vars": [...]}` or clear it, because the old code cannot read a list. The moved organizations lose env var redaction until an admin sets it again. Stored attestations keep `[REDACTED]`. The old code ignores `commit_author_hash`. | `app/controlplane/` |

## User-facing changes

### API

R-001, R-002, R-003, and R-007. `organization.proto` (update request), `response_messages.proto` (`OrgItem`, `EnvVarRedaction`), and `workflow_run.proto` (init response and store request) in `app/controlplane/api/controlplane/v1/`:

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

 message AttestationServiceInitResponse {
   message Result {
     repeated string redacted_env_vars = 10;
+    bool pii_redaction = 11;
   }
 }

 message AttestationServiceStoreRequest {
   bytes attestation_bundle = 5;
   string workflow_run_id = 2 [(buf.validate.field).string = {min_len: 1}];
   optional bool mark_version_as_released = 3;
+  // Hex SHA-256 of the commit author email, trimmed and lowercased. Only with PII redaction.
+  // Not part of the signed attestation
+  string commit_author_email_hash = 6 [(buf.validate.field).string.pattern = "^([0-9a-f]{64})?$"];
 }
```

### CLI

R-001 and R-002. `chainloop org update` and `chainloop org describe`:

```console
$ chainloop org update --name my-org --pii-redaction=true --redacted-env-var MY_OWNER
$ chainloop org describe
│ Organization │ my-org (role=owner)                 │
│              │ PII redaction: enabled              │
│              │ Redacted env vars: MY_OWNER         │
```

### Deployment

R-006. A new warning in the control plane log, from `SaveAttestation` in `app/controlplane/pkg/biz/workflowrun.go`. It shows when a CLI without this feature pushes in an organization with PII redaction. **Operator action on upgrade:** watch this warning. Ship the release that rejects these pushes only after it stops for the moved organizations.

```console
WARN msg="PII redaction not applied by the CLI" org_id=<id> workflow_run_id=<id> fields="the commit author name, the commit author email, the PR info material \"pr-metadata-12\""
```

## Milestones

### M1: PII redaction, applied by the CLI and checked at push

**Done when:** an admin turns the setting on. An attestation in a GitHub pull request then shows `[REDACTED]` for the identity variables and the commit author, and `[REDACTED-n]` for the PR/MR logins of people. Its workflow run has the commit author hash, and the same author in another organization has a different hash. `org describe` shows the setting. Known identity organizations show PII redaction after the upgrade. The control plane stores a push from an older CLI, and logs a warning. Checked by the organization, crafter, PR info, push, and workflow run tests. Reuse first rung 2: it extends the env var redaction path and check.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 07 · Let an admin turn PII redaction on, and move the known identity organizations (R-001, R-002, R-003)</strong></summary>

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
<summary><strong>02 / 07 · Add the `org update` flags, and show the settings in the details (R-001, R-002)</strong></summary>

The CLI sends each field only when the user gives the flag, as for `--skip-runner-env-vars`. The details always show PII redaction, as enabled or disabled, and show the list when it has names. `--redacted-env-var` replaces `--env-var-redaction`, as a list flag like `--policies-allowed-hostnames`. An empty value clears the list.

| File | Change |
|------|--------|
| `app/cli/cmd/organization_update.go`, `organization_describe.go` | Add `--pii-redaction`, replace `--env-var-redaction`, and add the details lines. |
| `app/cli/pkg/action/org_update.go`, `membership_list.go` | Send and read the fields. Delete `env_var_redaction.go`. |
| `app/cli/documentation/cli-reference.md` | Regenerate. |

</details>

<details>
<summary><strong>03 / 07 · Send the setting at init, and keep it in the attestation state (R-001, R-002)</strong></summary>

The init response sends `Organization.EnvVarsToRedact()` as `redacted_env_vars`, and `pii_redaction`. The crafter writes `pii_redaction` to the state, next to `redacted_env_vars`. Steps 04 and 05 read it there.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/workflow_run.proto`, `pkg/attestation/crafter/api/attestation/v1/crafting_state.proto` | Add the fields, then `buf format -w` and `make api`. |
| `app/controlplane/internal/service/attestation.go` | Fill the fields from the organization. |
| `app/cli/pkg/action/attestation_init.go`, `pkg/attestation/crafter/crafter.go` | Copy the value to `InitOpts` and to the state. |

</details>

<details>
<summary><strong>04 / 07 · Store `[REDACTED]` as the commit author, after the platform verifies the commit (R-004)</strong></summary>

In `initialCraftingState`, after `verifyCommitWithPlatform`, the crafter replaces the name, and the email when it is not empty, with `envredaction.RedactedValue`.

| File | Change |
|------|--------|
| `pkg/attestation/crafter/crafter.go` | Replace the author fields when the option is on. |
| `pkg/attestation/crafter/crafter_test.go` | Add cases: on and off. The commit hash stays. |

</details>

<details>
<summary><strong>05 / 07 · Store numbered placeholders for the PR/MR logins of people, and mark the material (R-005)</strong></summary>

`prinfo.RedactIdentities` rewrites only the author login (or the author string of schema 1.0 to 1.2) and each reviewer login. Change it to give `[REDACTED-0]` to the author and the next numbers to the reviewers, and the same number to the same login. It keeps the login of an account with the type `Bot`, and of an author string that ends in `[bot]`. A bot does not take a number. An account with no login gets the next number. The PR info crafter stores the bytes with `withContentOverride`, returns them in `CraftResult.Content` for policies, and sets `AnnotationMaterialPIIRedacted`. With PII redaction off, `stageMaterial` drops a marker from a contract or a runtime annotation.

| File | Change |
|------|--------|
| `pkg/prinfo/redact.go` | Change `RedactIdentities`: numbers instead of one placeholder, and no change for bots. |
| `app/controlplane/api/controlplane/v1/workflow_run.proto`, `pkg/attestation/crafter/api/attestation/v1/crafting_state.proto` | Change the `pii_redaction` comments to name the numbered placeholders, then `make api`. |
| `pkg/attestation/crafter/api/attestation/v1/crafting_state.go` | Add the annotation key. |
| `pkg/attestation/crafter/materials/materials.go`, `chainloop_pr_info.go` | Add the option, redact, override the content, and set the annotation. |
| `pkg/attestation/crafter/crafter.go` | Fill the option from the state, and drop a marker that the crafter did not set. |
| `pkg/prinfo/redact_test.go`, `pkg/attestation/crafter/materials/chainloop_pr_info_test.go`, `pkg/attestation/crafter/crafter_test.go` | Add cases: object author and reviewers, numbers in order, the same login twice, a bot author and reviewer, string author, no identities, invalid types, on and off, and a runtime marker. |

</details>

<details>
<summary><strong>06 / 07 · Log a warning for a commit author or PR info that is not redacted at push (R-006)</strong></summary>

Both callers decode the statement once, and `validatePredicate` gets it. `validatePIIRedaction` reads the authors with `chainloop.GitHeadAuthors`, and checks the marker of each `CHAINLOOP_PR_INFO` material. It returns the list of fields and no error, and `validatePredicate` returns that list too. `ValidateAttestationContract` ignores the list. `SaveAttestation` logs one warning with the list, the organization, and the workflow run, so that a push with an external CAS logs it once. A redacted variable in clear still fails the push.

| File | Change |
|------|--------|
| `pkg/attestation/renderer/chainloop/chainloop.go`, `v02.go` | Add `GitHeadAuthors` and `PredicateFromStatement`, and export the author keys. |
| `app/controlplane/pkg/biz/workflowrun.go` | Extract the statement, and add the check to `validatePredicate`. |
| `app/controlplane/pkg/biz/testhelpers/database.go` | Add a `WithLogger` option, so that a test can read the log. |
| `app/controlplane/pkg/biz/redaction_test.go`, `workflowrun_contract_integration_test.go` | Add cases: a clear name, a clear email, an unmarked material, all at once, and the redacted, empty, and off cases. Check the returned list in `redaction_test.go`, and that the integration test stores the attestation with no error and logs a warning with the organization ID, the run ID, and the fields. |

</details>

<details>
<summary><strong>07 / 07 · Keep a hash of the commit author email on the workflow run (R-007)</strong></summary>

The crafter hashes the email in `initialCraftingState`, before step 04 replaces the author, when `InitOpts.PIIRedaction` is on. It writes the hex SHA-256 of the trimmed, lowercased email to `CraftingState.commit_author_email_hash`. That field is outside the `Attestation` message, so the statement does not contain it. The push action sends it in the store request. `SaveAttestation` gets it as an option. When the organization has PII redaction on at push, it stores `hex(sha256(orgID + ":" + received hash))`. `WorkflowRun.CommitAuthorHash` returns it to the usage count.

| File | Change |
|------|--------|
| `pkg/attestation/crafter/api/attestation/v1/crafting_state.proto`, `app/controlplane/api/controlplane/v1/workflow_run.proto` | Add the fields, then `buf format -w` and `make api`. |
| `pkg/attestation/crafter/crafter.go`, `app/cli/pkg/action/attestation_push.go` | Compute the hash, and send it through a new parameter of `pushToControlPlane`. Extract the build of `AttestationServiceStoreRequest` into a function that the test calls. |
| `app/controlplane/pkg/data/ent/schema/workflowrun.go` | Add the column, then `make generate` and `make migration_sync`. |
| `app/controlplane/internal/service/attestation.go` | Pass the hash to `storeAttestation`, and to both of its calls to `SaveAttestation`. |
| `app/controlplane/pkg/biz/workflowrun.go`, `pkg/data/workflowrun.go`, `biz/mocks/WorkflowRunRepo.go` | Add the option and `WorkflowRun.CommitAuthorHash`, hash with the organization ID, and pass the value to `SaveAttestationBundle` and `SaveAttestationDigest`, which get a `commitAuthorHash string` parameter. Read the column in `entWrToBizWr`. Generate the mocks again. |
| `app/controlplane/pkg/biz/referrer_integration_test.go`, `pkg/data/workflowrunevent_integration_test.go` | Pass an empty hash to `SaveAttestationDigest`. |
| `pkg/attestation/crafter/crafter_test.go`, `app/cli/pkg/action/attestation_push_test.go`, `app/controlplane/pkg/biz/workflowrun_integration_test.go` | Add cases: the same email in other letter case, another email, another organization, PII redaction off at init, PII redaction off at push, and an empty email. Check that the statement has no hash, and that the function builds a store request with the hash of the state. A store request with an email in the hash field fails validation. |

</details>

Verify: `make -C app/controlplane test && make -C app/cli test && go test ./pkg/...`

## Open Questions

None.

## Skipped and risks

| Skipped step | Reason | Follow-up |
|--------------|--------|-----------|
| Reject a push with a commit author or PR info that is not redacted | Spec Non-goal (R-006): a later release, after the warnings stop for the moved organizations. | a new issue |
| Change the platform UI to the new fields | Outside this repository. It ships with the control plane deploy. | an issue in the platform repository |
| The usage count reads `WorkflowRun.CommitAuthorHash` | Outside this repository (spec Non-goal). | an issue in the repository of the usage count |
| An API to delete the hash, and its retention period | The legal owners decide them (spec Non-goal). | a new issue after their decision |

Not checked: a manual end-to-end run in a real GitHub or GitLab pull request.

| Risk | Mitigation |
|------|------------|
| With an older CLI, a user can set the marker annotation by hand. Then the control plane logs no warning, and the later release does not reject the push. With PII redaction off, a new CLI drops a marker from a contract or a runtime annotation. | The spec accepts a forged marker (D-002). |
| Until the later release, pipelines with an older CLI store the commit author and the PR/MR logins in clear, in organizations with PII redaction. | The control plane logs a warning for each such attestation. The release notes give the minimum CLI version and name the migration. |
