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

An org owner renames the organization with `chainloop organization update --new-name`. The CLI moves its saved organization to the new name and prints a link to the docs that list what keeps the old name. The audit log records each rename with the old and the new name. No other organization can take an old name.

### How

- The rename changes only the name of the organization. Each table links to the organization by its ID, so no other row changes.
- The existing organization update request gets a new name field. The rename runs the same name rules as the creation of an organization, and the owner-only check of the deletion of an organization.
- A new table of previous names keeps each old name reserved. Create and rename reject a name in this table. Both take a database lock on each name they read or reserve, so two requests cannot get the same name. A rename also locks the row of its organization.
- A new audit event, built like the existing organization events, records the rename.

## Architecture and impact

**Behavior (flow)**

What happens when an owner renames an organization? The control plane applies the name rules, changes the name and reserves the old one in one transaction, and records an audit event.

```mermaid
flowchart LR
  CLI[chainloop organization update]:::changed -->|sends new_name| API[Organization service Update]:::changed
  API -->|checks and renames| UC[Organization use case]:::changed
  UC -->|updates name| ORG[(organizations)]
  UC -->|stores old name| PREV[(org_previous_names)]:::new
  UC -->|dispatches OrganizationRenamed| AUD[Audit log]:::changed
  CLI -->|saves new name| CFG[CLI config]:::changed
  classDef new fill:#d4f7d4,stroke:#2e7d32
  classDef changed fill:#fff4c2,stroke:#b8860b
```

Green: new. Yellow: changed. No color: unchanged.

**Data model**

One new table holds the reserved old names. The `organizations` table does not change. Organizations are soft-deleted, and their old names stay reserved after that.

```mermaid
erDiagram
  organizations ||--o{ org_previous_names : "reserves"
  org_previous_names {
    uuid id "new"
    string name "new, unique"
    uuid organization_id "new"
    timestamp created_at "new"
  }
```

- Control plane: owns the rename, the name rules, the previous names, the locks, and the audit event.
- CLI: sends the new name, checks the response, and moves its saved organization to it.

| Impact on | What changes | Where |
|-----------|--------------|-------|
| Users | Org owners can rename the organization. After a rename, API tokens fail in the CLI when `.chainloop.yml` or `--org` has the new name, because the CLI compares the token organization with it. Members must update `--org`, `.chainloop.yml`, contracts with `metadata.organization`, and `org/name` policy and framework refs. SSO users must rename their IdP groups. See User-facing changes. | `app/controlplane/`, `app/cli/` |
| Other parts of the product | Not changed by this plan, listed in the docs: the Prometheus scrape and the server registries by `org_name` stop for the old name. Organization onboarding in the server config skips an organization with a name it cannot find. Old attestations keep the old name. | None. |
| Data and migrations | New table `org_previous_names` with a unique index on `name` and a foreign key to `organizations`. A new table only: no lock on existing tables, no backfill. | `app/controlplane/pkg/data/ent/schema/`, `ent/migrate/migrations/` |
| Rollout | One release of the control plane and the CLI. The docs page that the CLI links to goes live before the release. | `app/controlplane/`, `app/cli/` |
| Compatibility | An older CLI does not send `new_name`, so nothing changes for it. An older control plane ignores `new_name` and returns the old name. The new CLI then reports an error. | `app/cli/pkg/action/` |
| Rollback | Rename the organization back to its old name: the previous-name row of the same organization allows it. Rolling back the release keeps the `org_previous_names` table, which the old code does not read. | `app/controlplane/pkg/biz/` |

## User-facing changes

### API

`app/controlplane/api/controlplane/v1/organization.proto` (R-001)

```diff
   // Redaction of environment variable values in new attestations. Not set means no change.
   EnvVarRedaction env_var_redaction = 11;
+
+  // New name of the organization. Not set means no change.
+  // The old name stays reserved, so no other organization can take it.
+  optional string new_name = 12;
 }
```

### CLI

`chainloop organization update` (R-001, R-002, R-005)

```console
$ chainloop organization update --name dan-demos --new-name demos
INF Organization updated!
INF References to "dan-demos" keep the old name: https://docs.chainloop.dev/guides/rename-organization

$ chainloop organization update --name demos --new-name admin
ERR organization name 'admin' is reserved and cannot be used

$ chainloop organization update --name demos --new-name acme
ERR organization already exists
```

### Audit log

`app/controlplane/pkg/auditor/events/testdata/organization/org_renamed.json`, new action type `OrganizationRenamed` (R-004):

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

**Done when:** an org owner runs `chainloop organization update --name a --new-name b`. The organization is then `b`, a new organization cannot use `a`, and the audit log has an `OrganizationRenamed` entry. Checked by `TestRename`, `TestConcurrentRename`, `TestCreateRejectsPreviousName`, the `OrgRenamed` golden test, and `TestCheckRenamed`.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 05 · Add the table of previous names, and reject them in the creation of an organization (R-003)</strong></summary>

A new ent schema `OrgPreviousName` with `name` (unique), `organization_id` (foreign key, no cascade: organizations are soft-deleted and their old names stay reserved), and `created_at`. `OrganizationRepo.Create` opens a transaction that takes `pg_advisory_xact_lock(hashtext(name))`. In that transaction, it rejects a name in this table with the same `AlreadyExists` error as a name that another organization uses.

| File | Change |
|------|--------|
| `app/controlplane/pkg/data/ent/schema/orgpreviousname.go` | New schema. |
| `app/controlplane/pkg/data/ent/schema/organization.go` | Add the `edge.To` of the previous names. |
| `app/controlplane/pkg/data/ent/` | Generated code, `go generate ./pkg/data/ent`. |
| `app/controlplane/pkg/data/ent/migrate/migrations/` | New migration and `atlas.sum`, `make migration_sync`. |
| `app/controlplane/pkg/data/organization.go` | Create in a transaction with the lock, and the check of the previous names. |
| `app/controlplane/pkg/biz/organization_integration_test.go` | Add `TestCreateRejectsPreviousName`, with a case that deletes the renamed organization and then creates an organization with its old name. |

</details>

<details>
<summary><strong>02 / 05 · Rename the organization in one transaction, with the create rules (R-001, R-002, R-003)</strong></summary>

`OrganizationUpdateOpts` gets `NewName *string`. When the caller sets it to a name that is not the current one, `Update` runs the reserved-name and DNS-1123 rules. The data layer then opens a transaction. First it locks the row of the organization (`SELECT ... FOR UPDATE` on its ID), and reads the current name under that lock. So two renames of the same organization run one after the other, and the second one sees the result of the first one. When the new name is the current name, it returns with no change. Then it takes the same lock as step 01 on the old name and on the new name, sorted by lock key (the `hashtext` value). When both names give the same key, it takes the lock once. The sort prevents a deadlock between two renames that swap names. So a create of the old name waits until the rename commits. It rejects a name that another organization uses or reserved. `Update` returns that as `NewErrAlreadyExistsStr("organization already exists")`, like `Create`. It sets the new name and adds the old name to `org_previous_names`. When the same organization reserved the old name before, the insert does nothing. It never deletes a row of `org_previous_names`. So a name that an organization takes back stays reserved, also after the organization is deleted.

| Input | Result |
|-------|--------|
| New name is the current name (read under the lock) | No change |
| New name is free | Renamed, old name reserved |
| New name is a previous name of the same organization | Renamed, that row kept, old name reserved |
| Another organization uses or reserved the new name | `AlreadyExists` |
| New name is `admin`, `default`, or not DNS-1123 | Validation error |

| File | Change |
|------|--------|
| `app/controlplane/pkg/biz/organization.go` | `NewName` in `OrganizationUpdateOpts`, the name rules in `Update`. |
| `app/controlplane/pkg/data/organization.go` | The rename transaction. |
| `app/controlplane/pkg/biz/mocks/OrganizationRepo.go` | Regenerate. |
| `app/controlplane/pkg/biz/organization_integration_test.go` | Add `TestRename` with the cases of the table above. Add a case for after the rename: the server accepts an existing API token and robot account, and lists the projects under the new name. Add `TestConcurrentRename`: two renames of the same organization at the same time both succeed, in order, and both old names stay reserved. A create and a rename that ask for the same name at the same time: exactly one succeeds. A create of the old name during a rename: it fails. A rename back and a delete: the name stays reserved. Two organizations that swap names at the same time: both get `AlreadyExists`, with no deadlock. |

</details>

<details>
<summary><strong>03 / 05 · Record each rename in the audit log (R-004)</strong></summary>

A new event `OrgRenamed` embeds `OrgBase` (the new name and the ID) and adds `OldName`. It has its own `ActionInfo` that requires `OldName`. Action type `OrganizationRenamed`. The description uses `GetActorIdentifier`: "<actor> renamed the organization <old> to <new>". `Update` dispatches it after the transaction commits.

| File | Change |
|------|--------|
| `app/controlplane/pkg/auditor/events/organization.go` | Add `OrgRenamed`. |
| `app/controlplane/pkg/auditor/events/organization_test.go` | Add a case for `OrgRenamed`. |
| `app/controlplane/pkg/auditor/events/testdata/organization/org_renamed.json` | New golden file. |
| `app/controlplane/pkg/biz/organization.go` | Dispatch the event in `Update`. |

</details>

<details>
<summary><strong>04 / 05 · Accept a new name in the Update RPC (R-001)</strong></summary>

Add `optional string new_name = 12` as in the API snippet. The service passes it to `OrganizationUpdateOpts.NewName`. When `new_name` is set, the service also checks a new owner-only policy `PolicyOrganizationRename`, with `withForceRBAC()`, the same way as `Delete`. An admin who is not an owner gets a permission error.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/organization.proto` | Add `new_name`. |
| `app/controlplane/api/` generated code | Regenerate with `make api`. |
| `app/controlplane/pkg/authz/authz.go` | Add `PolicyOrganizationRename`, granted to `RoleOwner` only. |
| `app/controlplane/internal/service/organization.go` | Check the policy when `new_name` is set, and pass `NewName`. |
| `app/controlplane/internal/service/organization_test.go` | Add a test: an admin who is not an owner gets a permission error for a rename, and the other settings still update. |

</details>

<details>
<summary><strong>05 / 05 · Add the --new-name flag, and move the saved organization to it (R-001, R-005)</strong></summary>

`chainloop organization update` gets `--new-name`. An older control plane ignores the field. So the action calls a pure function `checkRenamed(newName, response)`. When the response name is not the new name, it fails with "the control plane does not support renaming organizations". After a rename, the command calls `setLocalOrganization` with the new name when the saved `organization` value is the old name. It prints the docs link.

| File | Change |
|------|--------|
| `app/cli/cmd/organization_update.go` | Add the flag, the saved organization update, and the info line. |
| `app/cli/pkg/action/org_update.go` | Send `NewName` only when `--new-name` is set, and call `checkRenamed`. |
| `app/cli/pkg/action/org_update_test.go` | New file. Add `TestCheckRenamed`. |

</details>

Verify: `make -C app/controlplane test && go test ./app/cli/pkg/action/...`

## Open Questions

None.

## Skipped and risks

| Skipped step | Reason | Follow-up |
|--------------|--------|-----------|
| Update stored copies: token claims, Prometheus config, onboarding config | Non-goal of the spec (D-001) | none |
| Compare the CLI token check by org ID, not by name | Non-goal of the spec | none |
| A rename action in a web UI | Non-goal of the spec | none |

Not checked: the cross-org rules of the public policy provider for `org/name` refs. We did not run the last command of the milestone.

| Risk | Mitigation |
|------|------------|
| A create and a rename at the same time get the same name, because each unique index covers one table | Both take `pg_advisory_xact_lock` on each name they read or reserve, before they check and write. A rename locks the old and the new name, sorted by lock key. |
| Two renames of the same organization at the same time read the same old name | The rename locks the row of the organization before it reads the current name. |
| The CLI prints a link to a docs page that is not live yet | The docs page goes live before the release. |
