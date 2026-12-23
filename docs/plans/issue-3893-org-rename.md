---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3893
spec: docs/specs/issue-3893-org-rename.md
skill: br:eng-plan 1.74.0
---

<!--
AGENT INSTRUCTIONS. Keep this comment.

Build only the steps of one milestone, as one PR that cites the milestone and its requirements. Before you add anything that this plan does not name, stop and ask the human. A vague word such as "secure" means the baseline that the product already has.

When a step does not work, stop and tell the human. A change to a requirement or a decision goes in the spec, through br:eng-spec. Do not answer an open question by yourself.

After each change to this plan, run br:eng-ste100 on the changed prose and br:eng-plan --validate on the latest text, before you commit or push.
-->

# Plan issue-3893: Rename an organization

## Overview

### Today

An org owner cannot change the name of an organization. An owner who picked a temporary name must keep it, or create a new organization.

### After this plan

An org owner renames the organization with `chainloop organization update --new-name`. The CLI warns about the impact and asks for confirmation before sending the rename. It updates its saved organization if it matches the old name. The audit log records each rename with the old and the new name. The old name becomes free, as the name of a deleted organization does today.

### How

- The rename changes only the name of the organization. Each table links to the organization by its ID, so no other row changes.
- The existing organization update request gets a new name field. The rename runs the same name rules as the creation of an organization, and the owner-only check of the deletion of an organization.
- The existing unique index on the name rejects a name that another organization uses. This is also true when two requests ask for the name at the same time. A rename locks the row of its organization, so the audit event gets the right old name.
- A new audit event, built like the existing organization events, records the rename.

## Architecture and impact

**Behavior (flow)**

What happens when an owner renames an organization? The control plane applies the name rules, changes the name in one transaction, and records an audit event.

```mermaid
flowchart LR
  CLI[chainloop organization update]:::changed -->|sends new_name| API[Organization service Update]:::changed
  API -->|checks and renames| UC[Organization use case]:::changed
  UC -->|updates name| ORG[(organizations)]
  UC -->|dispatches OrganizationRenamed| AUD[Audit log]:::changed
  CLI -->|saves new name| CFG[CLI config]:::changed
  classDef changed fill:#fff4c2,stroke:#b8860b
```

Yellow: changed. No color: unchanged. No code layers diagram: this flow already shows each layer that changes.

- Control plane: owns the rename, the name rules, the row lock, and the audit event.
- CLI: sends the new name, checks the response, and moves its saved organization to it.

| Impact on | What changes | Where |
|-----------|--------------|-------|
| Users | Org owners can rename the organization. After a rename, API tokens fail in the CLI when `.chainloop.yml` or `--org` has the new name, because the CLI compares the token organization with it. Members must update `--org`, `.chainloop.yml`, contracts with `metadata.organization`, and `org/name` policy and framework refs. SSO users must rename their IdP groups before the rename, because another organization can take the old name. See User-facing changes. | `app/controlplane/`, `app/cli/` |
| Metrics endpoint | The endpoint verifies the API token row and finds its organization by ID. It does not trust the `org_name` claim. | `app/controlplane/internal/service/prometheus.go`, `app/controlplane/internal/usercontext/apitoken_middleware.go` |
| Other parts of the product | Not changed by this plan, listed in the appendix of the spec: the Prometheus metrics configuration by organization name stops for the old name. Organization onboarding in the server config skips an organization with a name it cannot find. Old attestations keep the old name. | None. |
| Data and migrations | None. The rename uses the existing `organizations.name` column and its unique index. | None. |
| Rollout | One release of the control plane and the CLI. The docs page is a follow-up. The spec appendix lists the consequences and the migration steps. | `app/controlplane/`, `app/cli/` |
| Compatibility | An older CLI does not send `new_name`. An older control plane ignores `new_name` and returns the old name. The new CLI reports an error. It sends no settings in the rename request, so the older server cannot apply a partial update. | `app/cli/cmd/`, `app/cli/pkg/action/` |
| Rollback | Rename the organization back to its old name, when no other organization took it. Rolling back the release needs no data change. | None. |

## User-facing changes

### API

`app/controlplane/api/controlplane/v1/organization.proto` (R-001)

```diff
   // Redaction of environment variable values in new attestations. Not set means no change.
   EnvVarRedaction env_var_redaction = 11;
+
+  // New name of the organization. Not set means no change.
+  // The old name becomes free, so another organization can take it.
+  optional string new_name = 12;
 }
```

### CLI

`chainloop organization update` (R-001, R-002, R-004)

```console
$ chainloop --org dan-demos organization update --name dan-demos --new-name demos
Rename organization "dan-demos" to "demos"? Existing CLI automations may need new API tokens, and another organization can take the old name
Please confirm to continue y/N
y
INF Organization updated!
INF References to "dan-demos" keep the old name, and another organization can now take it. Existing CLI automations may need new API tokens

$ chainloop --org demos organization update --name demos --new-name admin --yes
ERR validation error: organization name 'admin' is reserved and cannot be used

$ chainloop --org demos organization update --name demos --new-name acme --yes
ERR duplicated: organization already exists

$ chainloop --org demos organization update --name demos --new-name acme --block=false
ERR if any flags in the group [new-name block] are set none of the others can be; [block new-name] were all set
```

### Audit log

`app/controlplane/pkg/auditor/events/testdata/organization/org_renamed.json`, new action type `OrganizationRenamed` (R-003):

```json
{
  "ActionType": "OrganizationRenamed",
  "TargetType": "Organization",
  "TargetID": "2089bb36-e27b-428b-8009-d015c8737c54",
  "ActorType": "USER",
  "ActorID": "1089bb36-e27b-428b-8009-d015c8737c54",
  "ActorEmail": "john@cyberdyne.io",
  "ActorName": "John Connor",
  "OrgID": "2089bb36-e27b-428b-8009-d015c8737c54",
  "Description": "John Connor renamed the organization cyberdyne to skynet",
  "Info": {
    "org_id": "2089bb36-e27b-428b-8009-d015c8737c54",
    "org_name": "skynet",
    "old_name": "cyberdyne"
  },
  "Digest": "sha256:<generated>"
}
```

## Milestones

### M1: Let org owners rename an organization from the CLI

**Done when:** an org owner runs `chainloop organization update --name a --new-name b`. The CLI warns about the impact and asks for confirmation. After the owner confirms, the organization is `b`, a saved selection of `a` becomes `b`, and the audit log has an `OrganizationRenamed` entry.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 04 · Rename the organization in one transaction, with the create rules (R-001, R-002)</strong></summary>

`OrganizationUpdateOpts` gets `NewName *string`. When the caller sets it, `Update` runs the reserved-name and DNS-1123 rules of `Create`. The data layer then opens a transaction. It locks the row of the organization (`SELECT ... FOR UPDATE` on its ID), and reads the current name under that lock. So two renames of the same organization run one after the other, and the audit event of each one gets the right old name. When the new name is the current name, it returns with no change. Else it sets the new name. The existing unique index on `name` (`deleted_at IS NULL`) rejects a name that another organization uses. `Update` returns that as `NewErrAlreadyExistsStr("organization already exists")`, like `Create`.

| Input | Result |
|-------|--------|
| New name is the current name (read under the lock) | No change, no audit event |
| New name is free, or the old name of another organization | Renamed |
| Another organization uses the new name | `AlreadyExists` |
| New name is `admin`, `default`, or not DNS-1123 | Validation error |

| File | Change |
|------|--------|
| `app/controlplane/pkg/biz/organization.go` | `NewName` in `OrganizationUpdateOpts`. Move the name rules of `doCreate` to `validateOrgName`, and call it in `Update`. Map `IsErrAlreadyExists` to `NewErrAlreadyExistsStr`. |
| `app/controlplane/pkg/data/organization.go` | `Update(ctx, id, opts) (*Organization, oldName string, error)`. When `NewName` is set, the row lock (the `ForUpdate` pattern of `workflowcontract.go`), the read, the new name and the other settings run in one transaction. Map `ent.IsConstraintError` to `biz.NewErrAlreadyExists`, like `Create`. `oldName` is empty when the name did not change. |
| `app/controlplane/pkg/biz/mocks/OrganizationRepo.go` | The new `Update` signature. |
| `app/controlplane/pkg/biz/workflow_integration_test.go`, `workflowrun_integration_test.go`, `workflowrun_contract_integration_test.go` | Take the new return value of `Update`. |
| `app/controlplane/pkg/biz/export_test.go` | A test helper that records the audit events. |
| `app/controlplane/pkg/biz/organization_integration_test.go` | Add `TestRename` with the cases of the table above. Add a case for after the rename: the server accepts an existing API token and robot account, and lists the projects under the new name. A new organization can then take the old name. Add `TestConcurrentRename`: two renames of the same organization at the same time both succeed, in order. A create and a rename that ask for the same name at the same time: exactly one succeeds. |
| `app/controlplane/internal/usercontext/apitoken_middleware.go` | Export `VerifyAPIToken`: the token row checks of the gRPC middleware (lookup, claims, revocation), so that the metrics endpoint uses the same checks. |
| `app/controlplane/internal/service/prometheus.go` | Verify the token with `VerifyAPIToken` and find its organization by ID. Do not trust the `org_name` claim, because another organization can take the old name. |
| `app/controlplane/internal/service/prometheus_test.go` | A token of a renamed organization cannot read the metrics under the old name. Revoked and unknown tokens get an authentication error. |
| `app/controlplane/internal/usercontext/apitoken_middleware_integration_test.go` | After a rename, a token of the organization passes the API and the attestation entry points. It selects its own organization, also when another organization takes the old name. |

</details>

<details>
<summary><strong>02 / 04 · Record each rename in the audit log (R-003)</strong></summary>

A new event `OrgRenamed` embeds `OrgBase` (the new name and the ID) and adds `OldName`. It has its own `ActionInfo` that requires `OldName`. Action type `OrganizationRenamed`. The description uses `GetActorIdentifier`: "<actor> renamed the organization <old> to <new>". `Update` dispatches it after the transaction commits.

| File | Change |
|------|--------|
| `app/controlplane/pkg/auditor/events/organization.go` | Add `OrgRenamed`. |
| `app/controlplane/pkg/auditor/events/organization_test.go` | Add a case for `OrgRenamed`. |
| `app/controlplane/pkg/auditor/events/testdata/organization/org_renamed.json` | New golden file. |
| `app/controlplane/pkg/biz/organization.go` | Dispatch the event in `Update` when `oldName` is not empty. |

</details>

<details>
<summary><strong>03 / 04 · Accept a new name in the Update RPC (R-001)</strong></summary>

Add `optional string new_name = 12` as in the API snippet. The service passes it to `OrganizationUpdateOpts.NewName`. When `new_name` is set, the service also checks the owner-only policy `PolicyOrganizationRename` with `withForceRBAC()`. The service passes the selected organization's ID to the use case. The use case checks the caller's membership by that ID and requires the owner role for a rename. It uses the same ID for the write.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/organization.proto` | Add `new_name`. |
| `app/controlplane/api/` generated code | Regenerate with `make api`. |
| `app/controlplane/pkg/authz/authz.go` | Add `ActionRename` and `PolicyOrganizationRename`, granted to `RoleOwner` only. |
| `app/controlplane/internal/service/organization.go`, `app/controlplane/pkg/biz/organization.go` | Check the policy and membership against the same organization ID used for the update. Pass `NewName`. |
| `app/controlplane/internal/service/organization_test.go` | Check owner-only renames, including when the request still has an owner role but the stored membership is now admin. Check that admins can still update other settings. |
| `app/controlplane/pkg/biz/organization_integration_test.go`, `app/controlplane/pkg/biz/apitoken_stale_revoker_integration_test.go` | Pass organization IDs to the use case. |

</details>

<details>
<summary><strong>04 / 04 · Add the --new-name flag, and move the saved organization to it (R-001, R-004)</strong></summary>

`chainloop organization update` gets `--new-name`. The command rejects settings flags in the same invocation. Before sending a rename, it warns about old references. It uses the existing confirmation prompt and accepts `--yes` to skip the prompt. An older control plane ignores the field. When the response name differs from the new name, the CLI reports that the control plane does not support renaming organizations. After a successful rename, the CLI repeats the warning and reads the saved organization from the config file. If it matches the old name, the CLI writes the new name. Flag and environment overrides apply only to the current invocation.

| File | Change |
|------|--------|
| `app/cli/cmd/organization_update.go` | Add the flag, confirmation prompt, saved organization update, and warning. |
| `app/cli/cmd/organization_update_test.go` | Cover a canceled rename and the text of its prompt, and a rejected mixed update. Cover a rename with `--yes` against a fake control plane: no prompt, the repeated warning, and the update of a matching saved organization. |
| `app/cli/pkg/action/org_update.go` | Send `NewName` only when `--new-name` is set, and call `checkRenamed`. |
| `app/cli/pkg/action/org_update_test.go` | New file. Add `TestCheckRenamed`. |
| `app/cli/documentation/cli-reference.md` | Regenerate. |

</details>

Verify: `make -C app/controlplane test && go test ./app/cli/cmd ./app/cli/pkg/action/...`

## Open Questions

None.

## Skipped and risks

| Skipped step | Reason | Follow-up |
|--------------|--------|-----------|
| Update stored copies: token claims, Prometheus config, onboarding config | Non-goal of the spec (D-001) | none |
| Compare the CLI token check by org ID, not by name | Non-goal of the spec | none |

| Risk | Mitigation |
|------|------------|
| A create and a rename at the same time get the same name | The existing unique index on `name` rejects the second one. |
| Two renames of the same organization at the same time read the same old name | The rename locks the row of the organization before it reads the current name. |
