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

Org owners get the ability to rename their organization, from the API and the CLI. The rename changes only the name. Copies of the old name in API tokens, attestations, user files and sent links stay as they are (D-001). The old name stays reserved, so no other organization can take it. Each rename adds an audit log entry. Today an owner who picked a temporary name must keep it, or create a new organization and move everything to it.

## Problem

- The control plane has no way to change the name of an organization. It had a rename, and the project took it out in 2024.
- Since then, more parts of the product keep a copy of the name. Examples are API tokens, signed attestations, policy references, contracts, CLI configuration, and SSO group names. A rename that does not say what it leaves behind breaks these in ways the owner does not expect.
- When an organization releases a name, a different organization can take it. Old references and SSO group mappings with that name then go to the other organization.

## Goals and Non-Goals

- Goal: an org owner renames the organization, and knows what to update before the rename.
- Goal: the old name never resolves to a different organization.
- Non-goal: update the copies of the old name (D-001).
- Non-goal: accept the old name as an alias. Follow-up: none.
- Non-goal: change the CLI check that compares the organization in an API token with the selected organization. The docs say to create new API tokens. Follow-up: none.
- Non-goal: rename other resources. Each resource links to its organization by ID, so no other record changes.
- Non-goal: a rename action in a web UI. A UI can use the same API.
- In scope: reserved old names (R-003). The project could build them first. But without them, a rename lets another organization take the old name.

## Requirements

### R-001: Org owners can rename the organization
The control plane MUST let an org owner of the organization change its name, from the API and the CLI. Members who are not owners, admins included, MUST get a permission error. Projects, workflows, API tokens, robot accounts and integrations MUST keep working on the server after the rename. An older control plane ignores the new name. Then the CLI MUST report that the control plane does not support renaming organizations.
- Done when: after a rename, the server accepts the existing API tokens and robot accounts. It lists the projects of the organization under the new name.

### R-002: The new name follows the rules of a new organization name
The control plane MUST reject a new name that the creation of an organization rejects. These are an invalid format, a reserved name, and a name that another organization uses.

### R-003: Old names stay reserved
The control plane MUST reject an old name of an organization when a different organization tries to take it, at creation or at rename. The reservation MUST stay after the organization is deleted. The organization that had the name MUST be able to take it back. Its reservation stays after it takes the name back.
- Done when: a creation and a rename that run at the same time cannot both get the same name.

### R-004: Each rename adds an audit log entry
The control plane MUST add an audit log entry for each rename, with the actor, the organization, the old name and the new name.

### R-005: The CLI follows the rename
After a rename, the CLI SHOULD move its saved organization to the new name. It SHOULD print a link to the docs that list what keeps the old name.

## Constraints

- Self-hosted operators upgrade the control plane and the CLI on their own schedule. So a new CLI can talk to an older control plane.
- Signed attestations cannot change. A rewrite breaks their signatures.

## Proposal

**What the user does.** An org owner runs the organization update command with a new name. The CLI saves the new name as its selected organization, and prints the docs link.

**Architecture.**

- **Control plane.** The existing organization update request gets an optional new name. That request already has the selected-organization check. A rename also needs the owner role, with the same check as the deletion of an organization. The control plane runs the checks of R-002, and checks the list of reserved old names (R-003). In one transaction, it locks the organization, changes the name and adds the old name to the list. Creation and rename lock each name that they read or reserve, for the length of the transaction. A rename locks both its old and its new name. So a creation of the old name waits until the rename commits, and two requests cannot take the same name. After the commit, the control plane sends the rename event to the audit log, like the existing organization events.
- **CLI.** The update command gets a new name option. It compares the name in the response with the new name, because an older control plane ignores the field and returns the old name.

```mermaid
sequenceDiagram
  actor Owner as Org owner
  participant CLI
  participant CP as Control plane
  participant DB as Database
  participant Audit as Audit log
  Owner->>CLI: Renames the organization
  CLI->>CP: Sends the update with the new name
  CP->>CP: Checks owner role and name rules
  CP->>DB: Locks the organization, then the old and new names, checks reserved names
  CP->>DB: Changes the name, reserves the old name
  CP->>Audit: Records the rename with the old and new name
  CP-->>CLI: Returns the organization with the new name
  CLI-->>Owner: Saves the new name, prints the docs link
```

## Decision Record

### D-001: Keep the copies of the old name, and document them
The rename changes only the name of the organization. It does not update copies of the old name. The docs list them.
- Why: many copies are out of reach of the control plane (signed attestations, user files, CI configuration, IdP groups, sent links). Updating only some copies does not make the rename safe, and it adds a sync path for each copy.
- Alternatives considered:
  - Update every copy that the control plane stores: it cannot reach the copies outside the product, and signatures forbid changes to attestations.
  - Keep the old name as an alias that still resolves: a second name for each lookup, and a larger change to authentication.
- Source: drafting

### D-002: Reserve old names forever
An old name stays reserved for the organization that had it, also after that organization is deleted.
- Why: a name that another organization takes receives all the old references. SSO groups that use the old name would then provision users into that other organization. The existing reserved names are a fixed list in the code. It is the same for each instance, so it cannot hold the old names of one instance. The existing unique name rule covers only current names. So the old names need their own list. Creation and rename lock the name, because the uniqueness of one name then spans two lists.
- Alternatives considered:
  - Free the name, and warn in the docs, as some code hosts do: it leaves the takeover open.
  - Free the name when the organization is deleted: the old references of a deleted organization still exist outside the product.
- Source: drafting

## Open Questions

None.

## Risks

| Risk | Mitigation |
|------|------------|
| An owner renames without knowing what keeps the old name | The CLI prints the docs link after the rename. The docs list each place. |
| Old CI pipelines fail after the rename, because their API tokens and configuration have the old name | The docs tell the owner to update the configuration and create new API tokens. |
| Reserved names grow without limit | Renames are rare. The reserved names are one short record each. |

## Appendix: What keeps the old name

| Where | After a rename | What the user does |
|-------|----------------|--------------------|
| API tokens (the organization name in the token) | The CLI rejects the token when the selected organization has the new name. The server still accepts it. | Create new API tokens. |
| CLI selected organization, the organization flag, the CLI configuration file in the repository | The lookup by name fails. | Update to the new name. The CLI updates its own saved value. |
| Contracts and manifests with an organization in their metadata, policy and framework references with an organization | Applying them fails. | Update the organization in the files. |
| SSO group names that contain the organization name | Login provisioning skips the users, or fails. | Rename the IdP groups. |
| Organization onboarding in the deployment configuration | The control plane skips the organization. | Update the configuration. |
| Metrics configuration by organization name | Metrics stop for the organization. | Update the configuration. |
| Signed attestations | They keep the old name. | Nothing. They cannot change. |
| Links in notifications and webhooks | They keep the old name. | Nothing. New links use the new name. |
