---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3842
spec: docs/specs/issue-3842-scm-identity-redaction.md
skill: br:eng-plan 1.72.1
---

<!--
AGENT INSTRUCTIONS. Keep this comment.

Build only the steps of one milestone, as one PR that cites the milestone and its requirements. Before you add anything that this plan does not name, stop and ask the human. A vague word such as "secure" means the baseline that the product already has.

When a step does not work, stop and tell the human. A change to a requirement or a decision goes in the spec, through br:eng-spec. Do not answer an open question by yourself.

After each change to this plan, run br:eng-ste100 on the changed prose and br:eng-plan --validate on the latest text, before you commit or push.
-->

# Plan issue-3842: Redaction of source control identities

## Overview

### Today

Each new attestation stores the name and email of the author of the head commit. In a pull request or merge request, it also stores the logins of the author and the reviewers. The env var redaction setting does not hide them.

### After this plan

An organization admin turns on source control identity redaction. New attestations then store `[REDACTED]` for the commit author and for each PR/MR login. A push from a CLI that does not redact fails, and the error names the fields.

### How

- The setting takes the path of the env var redaction setting: the update API, the organizations table, the `attestation init` response, and the attestation state. Thus the CLI knows the setting before it reads the commit.
- The CLI replaces the commit author after it verifies the head commit at init. Thus the platform verification still uses the real commit.
- The PR info crafter replaces the logins with the content override that the AI session redaction uses, then adds a marker annotation. Thus the stored digest and the policies use only the redacted content.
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

Where does the setting go? It takes the path of the env var setting, through the CLI and the service, biz, and data layers of the control plane. No component is new.

**Data model**

```mermaid
erDiagram
    organizations {
        bool scm_identity_redaction "new"
    }
```

One new column with the default false. No backfill.

| Impact on | What changes | Where |
|-----------|--------------|-------|
| Users | Admins get `--scm-identity-redaction`. Attestations with the setting show `[REDACTED]` in the `git.head` annotations and in the PR info material. | `app/cli/`, `pkg/attestation/crafter/` |
| Other parts of the product | Policies and the attestation views read the redacted `git.head` annotations and PR info material. A policy that compares the PR author and the reviewers cannot tell them apart. | `pkg/attestation/`, `app/controlplane/pkg/biz/` |
| Data and migrations | The organizations table gets `scm_identity_redaction`, boolean, default false. A constant default does not rewrite the table. | `app/controlplane/pkg/data/ent/` |
| Rollout | Deploy the control plane, then release the CLI. No change outside this repository. | `app/controlplane/`, `app/cli/` |
| Compatibility | The API only adds fields. An older CLI fails at push only when the setting is on and the attestation has a commit author or a PR info material. | `app/controlplane/pkg/biz/` |
| Rollback | Turn the setting off. A code rollback leaves the column unused. Stored attestations keep `[REDACTED]`. | `app/controlplane/` |

## User-facing changes

### API

R-001. `app/controlplane/api/controlplane/v1/organization.proto`, the organization update request:

```diff
   EnvVarRedaction env_var_redaction = 11;
+  // Replace the commit author and the PR/MR logins with "[REDACTED]" in new attestations. Not set means no change.
+  optional bool scm_identity_redaction = 12;
 }
```

R-001. `app/controlplane/api/controlplane/v1/response_messages.proto`, `OrgItem`:

```diff
   EnvVarRedaction env_var_redaction = 13;
+  // Whether the commit author and the PR/MR logins are replaced with "[REDACTED]" in new attestations
+  bool scm_identity_redaction = 14;
```

R-001. `app/controlplane/api/controlplane/v1/workflow_run.proto`, the `attestation init` response result:

```diff
     repeated string redacted_env_vars = 10;
+    // Replace the commit author and the PR/MR logins with "[REDACTED]". The control plane enforces it at push.
+    bool scm_identity_redaction = 11;
   }
```

### CLI

R-001 and R-004. `chainloop org update`, `chainloop org describe`, and the push error:

```console
$ chainloop org update --name my-org --scm-identity-redaction=true
$ chainloop org describe
│ Organization │ Name: my-org                                │
│              │ Source control identity redaction: enabled  │
$ chainloop org update --name my-org --scm-identity-redaction=false
$ chainloop org describe
│ Organization │ Name: my-org                                │
│              │ Source control identity redaction: disabled │
$ chainloop attestation push
ERR the commit author name, the commit author email, and the PR info material "pr-metadata-12" must be redacted because of the organization source control identity redaction setting. Update the Chainloop CLI, or run the attestation again if the setting changed during the run
```

## Milestones

### M1: Source control identity redaction, applied by the CLI and enforced at push

**Done when:** an admin turns the setting on. An attestation in a GitHub pull request then shows `[REDACTED]` for the commit author and the PR/MR logins. `org describe` shows the setting. A push from an older CLI fails. Checked by the organization, crafter, PR info, and push tests. Reuse first rung 2: it extends the env var redaction path and check.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 06 · Let an admin turn the setting on and read it (R-001)</strong></summary>

The setting follows `skip_runner_env_vars`. A request without the field changes nothing.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/organization.proto`, `response_messages.proto` | Add the fields, then `buf format -w` and `make api`. |
| `app/controlplane/pkg/data/ent/schema/organization.go` | Add the column, then `make generate` and `make migration_sync`. |
| `app/controlplane/pkg/biz/organization.go`, `pkg/data/organization.go` | Add `SCMIdentityRedaction` to the organization and the update options, and store it. |
| `app/controlplane/internal/service/organization.go`, `context.go` | Map the fields. |
| `app/controlplane/pkg/biz/organization_integration_test.go` | Add cases: on, off, and no change. |

</details>

<details>
<summary><strong>02 / 06 · Add the `org update` flag, and show the setting in the details (R-001)</strong></summary>

The CLI sends the field only when the user gives the flag, as for `--skip-runner-env-vars`. The details always show the setting, as enabled or disabled.

| File | Change |
|------|--------|
| `app/cli/cmd/organization_update.go`, `organization_describe.go` | Add the flag and the details line. |
| `app/cli/pkg/action/org_update.go`, `membership_list.go` | Send and read the field. |
| `app/cli/documentation/cli-reference.md` | Regenerate. |

</details>

<details>
<summary><strong>03 / 06 · Send the setting at init, and keep it in the attestation state (R-001)</strong></summary>

The crafter writes `scm_identity_redaction` to the state, next to `redacted_env_vars`. Steps 04 and 05 read it there.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/workflow_run.proto`, `pkg/attestation/crafter/api/attestation/v1/crafting_state.proto` | Add the fields, then `buf format -w` and `make api`. |
| `app/controlplane/internal/service/attestation.go` | Fill the field from the organization. |
| `app/cli/pkg/action/attestation_init.go`, `pkg/attestation/crafter/crafter.go` | Copy the value to `InitOpts` and to the state. |

</details>

<details>
<summary><strong>04 / 06 · Store `[REDACTED]` as the commit author, after the platform verifies the commit (R-002)</strong></summary>

In `initialCraftingState`, after `verifyCommitWithPlatform`, the crafter replaces the name, and the email when it is not empty, with `envredaction.RedactedValue`.

| File | Change |
|------|--------|
| `pkg/attestation/crafter/crafter.go` | Replace the author fields when the option is on. |
| `pkg/attestation/crafter/crafter_test.go` | Add cases: on with an email, on with an empty email, and off. The hash and the verification stay. |

</details>

<details>
<summary><strong>05 / 06 · Store `[REDACTED]` for the PR/MR logins, and mark the material (R-003)</strong></summary>

`CraftingOpts.RedactSCMIdentities` comes from the state. After the existing validation, the PR info crafter decodes the evidence with `data` as `map[string]json.RawMessage`. It rewrites only two keys: `author` (a string, or the `login` of an object) and `reviewers` (decoded as `[]prinfo.Reviewer`, each `login` replaced). All other keys stay as they are. Thus a string author of schema 1.0 to 1.2 stays a string, and the `schema` value stays valid. It stores the bytes with `withContentOverride`, returns them in `CraftResult.Content` for policies, and sets `AnnotationMaterialSCMIdentitiesRedacted`.

| File | Change |
|------|--------|
| `pkg/attestation/crafter/api/attestation/v1/crafting_state.go` | Add the annotation key. |
| `pkg/attestation/crafter/materials/materials.go`, `chainloop_pr_info.go` | Add the option, redact, override the content, and set the annotation. |
| `pkg/attestation/crafter/crafter.go` | Fill the option from the state. |
| `pkg/attestation/crafter/materials/chainloop_pr_info_test.go` | Add cases: an object author and two reviewers, a string author, no reviewers, and off. Check the bytes, the digest, and the annotation. |

</details>

<details>
<summary><strong>06 / 06 · Reject a push that does not obey the setting (R-004)</strong></summary>

`validatePredicate` also gets the statement, which both callers can extract from their DSSE envelope. `validateSCMIdentityRedaction` reports a `git.head` author name or email that is not empty and not `[REDACTED]`, and each `CHAINLOOP_PR_INFO` material without the marker. One error names them all.

| File | Change |
|------|--------|
| `pkg/attestation/renderer/chainloop/chainloop.go` | Export the `author.name` and `author.email` keys. |
| `app/controlplane/pkg/biz/workflowrun.go` | Extract the statement, and add the check to `validatePredicate`. |
| `app/controlplane/pkg/biz/workflowrun_contract_integration_test.go` | Add `TestSaveAttestationEnforcesSCMIdentityRedaction`: the pre-CAS check and the save reject a clear author and an unmarked material. They accept the redacted, empty, and off cases. |

</details>

Verify: `make -C app/controlplane test && make -C app/cli test && go test ./pkg/attestation/...`

## Open Questions

None.

## Skipped and risks

| Skipped step | Reason | Follow-up |
|--------------|--------|-----------|
| Names and emails in commit message trailers | Non-goal of the spec. | none |

Not checked: a manual end-to-end run in a real GitHub or GitLab pull request.

| Risk | Mitigation |
|------|------------|
| With an older CLI, a user can set the marker annotation by hand. Then the push passes. A new CLI keeps the annotations that the crafter sets. | The spec accepts a forged marker (D-002). A follow-up can reserve the `chainloop.` annotation keys. |
| Pipelines with an older CLI fail at push after an admin turns on the setting. | The error tells the user to update the CLI. The release notes give the minimum CLI version. |
