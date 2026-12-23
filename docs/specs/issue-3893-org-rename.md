---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3893
prd:
---

<!--
AGENT INSTRUCTIONS. Keep this comment. Read it before you change this file.

This spec records a design that humans reviewed and approved. Do not change it as part of other work. Find the status of the parent ticket (the `ticket:` field) before you change anything. If you cannot find the status, or you are not sure which case below applies, do not change the spec. Ask the human first.

After each update to a spec that has not merged, automatically run br:eng-spec (`--validate`) on this spec before you commit or push. Do not wait for the human to request validation. This applies to every update, including removals, clarifications, and improvements to an open PR. An earlier validation does not cover later edits. Validation still requires the human's agreement before it changes the design.

- Ticket in design, and the spec PR is open: change the spec only through the br:eng-spec skill (`--revise`). The spec shows only the current design. Delete a dropped requirement or decision. Do not strike it through, and do not add a Decision Record entry to drop it. Keep the R-xxx and D-xxx IDs consecutive from 001: renumber after a delete or a reorder, and update every reference. The IDs become permanent only when the spec merges.
- Spec and implementation in the same PR, and the spec has not merged: change the spec directly so that it matches the implementation. Do not supersede or strike through. Delete a dropped requirement or decision, with no Decision Record entry to drop it. Record a new or changed design choice in the Decision Record. Keep the R-xxx and D-xxx IDs consecutive from 001: renumber after a delete or a reorder, and update every reference. Propose each design change to the human, and change the spec only after the human agrees.
- Ticket in progress, and the spec has merged: never rewrite or delete existing text. When the build changes a requirement or a decision, supersede it in the implementation PR. Add an entry with the next free ID that starts "Supersedes D-xxx." (or R-xxx). Strike through the heading and text of the old entry, and add "Superseded by D-yyy." under its heading. Name both IDs in the PR body. When the Summary, the Problem, or the main flow becomes wrong, it is a redesign: stop, and ask the human for a new spec. The owner records other differences with the shipped work through br:eng-spec (`--done`).
- Ticket done or canceled: the spec is frozen. Do not change, delete, or strike through any text. The only allowed edits are typo fixes, broken links, and the "Superseded by" line under the title. For a design change, write a new spec with br:eng-spec that supersedes this one.

When you implement this spec, build only what its requirements say. A vague word such as "secure" means the baseline the product already has for the same need, not a new mechanism. Propose a new mechanism to the human as a follow-up ticket.

When you review this spec, or before you add scope to it, check three things. No requirement contradicts another requirement, a Non-Goal, a Constraint, or a Decision Record entry. The most important requirements come first. The spec solves one problem: when a part can ship or be decided on its own, propose a separate spec instead of extending this one. Report each issue to the human. Do not fix it by yourself.

Do not answer an open question or a review comment on this spec by yourself. The answer is a design decision, and a human makes it. You can propose an answer and discuss it with a human. Change the spec or reply only after the human agrees.

When your code goes against this spec, say so in your PR. Supersede the entry when the spec has merged and the ticket is in progress.
-->

# Spec issue-3893: Rename an organization

## Summary

Org owners get the ability to rename their organization, from the API and the CLI. The rename changes only the name. Copies of the old name in API tokens, attestations, user files and sent links stay as they are (D-001). The old name becomes free, as the name of a deleted organization does today (D-002). Each rename adds an audit log entry. Today an owner who picked a temporary name must keep it, or create a new organization and move everything to it.

## Problem

- The control plane has no way to change the name of an organization. It had a rename, and the project took it out in 2024.
- Since then, more parts of the product keep a copy of the name. Examples are API tokens, signed attestations, policy references, contracts, CLI configuration, and SSO group names. A rename that does not say what it leaves behind breaks these in ways the owner does not expect.

## Goals and Non-Goals

- Goal: an org owner renames the organization, from the API or the CLI. The CLI warns about the impact (R-004).
- In scope: the CLI that performs the rename updates its saved selection when it matches the old name (R-004).
- Non-goal: update other copies of the old name (D-001).
- Non-goal: accept the old name as an alias. Follow-up: none.
- Non-goal: reserve the old name (D-002).
- Non-goal: change the CLI check that compares the organization in an API token with the selected organization. The CLI warning says that automations can need new API tokens. Follow-up: none.
- Non-goal: a migration guide in the docs. The appendix of this spec lists the consequences and the migration steps. Follow-up: a docs page, after this PR merges.
- Non-goal: rename other resources. Each resource links to its organization by ID, so no other record changes.

## Requirements

### R-001: Org owners can rename the organization
The control plane MUST let an org owner of the organization change its name, from the API and the CLI. Members who are not owners, admins included, MUST get a permission error, because a rename affects the organization as much as its deletion does. Projects, workflows, API tokens, robot accounts and integrations MUST keep working on the server after the rename. The server MUST find the organization of an API token by its ID, never by the name in the token. An organization that takes the old name later MUST get nothing that the control plane stores in its database for the renamed organization. Deployment configuration by organization name is out of scope (Risks). So are the metrics of the old name that each replica keeps in memory.
- Done when: after a rename, the server accepts the existing API tokens and robot accounts. It lists the projects of the organization under the new name. An old API token cannot read data or metrics of a new organization with the old name.

### R-002: The new name follows the rules of a new organization name
The control plane MUST reject a new name that the creation of an organization rejects. These are an invalid format, a reserved name, and a name that another organization uses.

### R-003: Each rename adds an audit log entry
The control plane MUST add an audit log entry for each rename, with the actor, the organization, the old name and the new name.

### R-004: The CLI warns the owner and updates the saved selection
The CLI MUST reject a rename command that includes any organization settings flags. Else an older control plane can apply the settings and ignore the rename. An older control plane ignores the new name. Then the CLI MUST report that the control plane does not support renaming organizations.
Before sending a rename, the CLI MUST explain the impact and ask for confirmation. The owner can skip the prompt with `--yes`. After the rename, the CLI MUST update the saved organization if it matches the old name. The CLI SHOULD repeat the warning after the rename so owners who skip the prompt still get it.
- Done when: the prompt names the old and the new name. It warns that automations can need new API tokens, and that the old name becomes free.

## Constraints

- Self-hosted operators upgrade the control plane and the CLI on their own schedule. So a new CLI can talk to an older control plane.
- Signed attestations cannot change. A rewrite breaks their signatures.

## Proposal

**What the user does.** An org owner runs the organization update command with a new name and answers the prompt.

**Architecture.**

- **Control plane.** The existing organization update request gets an optional new name. The control plane checks the selected organization's ID for owner permission and uses that ID for the update. It runs the checks of R-002. In one transaction, it locks the organization and changes the name. The lock makes two renames of the same organization run one after the other, so each audit entry has the right old name. The existing unique name rule rejects a name that another organization uses, also when two requests ask for the same name at the same time. After the commit, the control plane sends the rename event to the audit log, like the existing organization events.
- **CLI.** The update command gets a new name option. It compares the name in the response with the new name, because an older control plane ignores the field and returns the old name. The flag restriction in R-004 prevents an older control plane from applying settings while ignoring the rename.

```mermaid
sequenceDiagram
  actor Owner as Org owner
  participant CLI
  participant CP as Control plane
  participant DB as Database
  participant Audit as Audit log
  Owner->>CLI: Requests a rename
  CLI-->>Owner: Shows the impact and asks for confirmation
  Owner->>CLI: Confirms the rename
  CLI->>CP: Sends the update with the new name
  CP->>CP: Checks owner role and name rules
  CP->>DB: Locks the organization, changes the name
  CP->>Audit: Records the rename with the old and new name
  CP-->>CLI: Returns the organization with the new name
  CLI-->>Owner: Updates the saved name if it matches, repeats the warning
```

## Decision Record

### D-001: Keep the copies of the old name, and list them
The control plane changes only the name of the organization. The appendix of this spec lists the copies of the old name. The CLI warns about API tokens and the freed old name (R-004).
- Why: many copies are out of reach of the control plane (signed attestations, user files, CI configuration, IdP groups, sent links). Updating only some copies does not make the rename safe, and it adds a sync path for each copy.
- Alternatives considered:
  - Update every copy that the control plane stores: it cannot reach the copies outside the product, and signatures forbid changes to attestations.
  - Keep the old name as an alias that still resolves: a second name for each lookup, and a larger change to authentication.
- Source: drafting

### D-002: Free the old name, and list what to update first
After a rename, the old name is free, as the name of a deleted organization is today. Another organization can take it.
- Why: R-001 keeps the stored data and the API tokens with the organization ID. Stale user configuration and links can select the new holder of the name when the user has access to it. The policy provider checks references within the caller's organization. Stale SSO, onboarding and metrics configuration can also point to the new holder. Operators and IdP administrators can disable that configuration before the rename, and operators restart the control plane.
- Alternatives considered:
  - Reserve old names forever: it closes the takeover through configuration that nobody updated. It costs a list of old names, and locks in creation and rename. It also costs an error that confuses users who want a name that another organization used once. The operator controls this risk.
  - Hold the old name for a fixed time: configuration with the old name can stay for years. So a hold makes the risk only a little smaller.
- Source: [review](https://github.com/chainloop-dev/chainloop/pull/3894#discussion_r4831673580)

## Open Questions

None.

## Risks

| Risk | Mitigation |
|------|------------|
| An owner renames without knowing what keeps the old name | The CLI warns the owner and asks for confirmation before the rename. |
| CI pipelines that set the organization by name can fail from the rename until the owner updates them. With the new name in a repository config file or a trace attestation, the CLI rejects the old API token. With the old name, lookups by name can fail or select its new holder. New tokens can exist only after the rename. | The CLI warning says that automations can need new API tokens. The appendix lists the migration steps, and the docs page is a follow-up. |
| Another organization takes the old name, and IdP groups, onboarding, or metrics export configuration then point to it | The CLI warning does not cover this configuration. The appendix of this spec lists what operators disable before the rename, and the restart of the control plane. It also lists what they configure afterward. The docs page is a follow-up. Configuration by organization ID is a follow-up ([#3896](https://github.com/chainloop-dev/chainloop/issues/3896)). |

## Appendix: Consequences of a rename

### What changes

- The name of the organization changes. Its ID does not change.
- The old name becomes free. Another organization can take it (D-002). That organization gets nothing that the control plane stores in its database for the renamed organization (R-001). The exceptions are the configuration by name and the metrics in memory in the table below.
- The audit log gets a rename entry with the actor, the old name and the new name (R-003).

### What keeps working

These link to the organization by ID, so the rename does not affect them:

- Memberships, roles, groups and invitations.
- Projects, workflows, contracts, project versions, products and their history.
- API tokens and robot accounts on the server.
- Integrations, CAS backends and policies of the organization.
- A pipeline that authenticates only with an API token and does not set the organization.

### What keeps the old name

| Where | After a rename | What the user does |
|-------|----------------|--------------------|
| API tokens (the organization name in the token) | The server still accepts the token, because it resolves the organization by ID. The CLI rejects the token when a repository config file or a trace attestation sets the organization to the new name. | Create new API tokens where the pipeline sets the organization. |
| CLI selected organization, the organization flag and environment variable, and the CLI configuration file in the repository | A lookup for the old name can fail or select its new holder if the user has access. | Update explicit selections and repository config. The renaming CLI updates its saved value when it matches the old name (R-004). |
| Contracts and manifests with an organization in their metadata, policy and framework references with an organization | Old references can fail. Name-based resource commands can select the new holder if the user has access. | Update the organization in the files. |
| SSO group names that contain the organization name | Login provisioning skips the users, or fails. If another organization takes the old name, the groups add users to it. | Disable mappings that use the old name before the rename. Configure the mappings with the new name afterward. |
| Organization onboarding in the deployment configuration | The control plane skips the organization. If another organization takes the old name, the onboarding adds users to it. | Disable entries that use the old name before the rename. Configure the entries with the new name afterward. |
| The metrics endpoint URL in the scrape configuration of the user | The endpoint rejects the old name with the API token of the renamed organization. The new name works after the operator configures the metrics export with it. | Change the organization in the scrape URL to the new name, after the operator configures the metrics export. |
| Metrics export configuration by organization name | Metrics stop for the organization. Each control plane replica keeps the metrics of the old name in memory until it restarts. If another organization takes the old name, it gets the metrics of the old name and its own. | Disable entries that use the old name before the rename, and restart the control plane. Configure the entries with the new name afterward. |
| Signed attestations | They keep the old name. | Nothing. They cannot change. |
| Links in notifications and webhooks | Links keep the old name. A name-based link can fail or lead to the new holder if the user has access. | Replace old bookmarks or shared links with new ones. |

### What the user does to migrate

Before the rename:

1. Find the CI pipelines and the repository config files that set the organization by name.
2. Ask the operator of the instance to disable the SSO group mappings, onboarding entries and metrics export entries that use the old name. Then the operator restarts the control plane.
3. Tell the members of the organization the new name.

After the rename:

1. Create new API tokens for the pipelines that set the organization. Change each pipeline in one step. Set the new token. Set the new name in its repository config files, CI variables (`CHAINLOOP_ORGANIZATION`) and `--org` flags, and in its contracts, manifests and policy references. These pipelines can fail from the rename until this step. Then revoke the old tokens.
2. Ask each member to select the new organization in the CLI. The CLI that ran the rename updates its own saved selection (R-004).
3. Ask the operator to configure the SSO, onboarding and metrics export entries with the new name. Then change the organization in the metrics scrape URL to the new name.
4. Replace bookmarks and shared links that contain the old name.

Pipelines that use only an API token, and the signed attestations, need no change.
