---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3842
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

# Spec issue-3842: Redaction of personal data

## Summary

[Spec issue-3841](issue-3841-runner-env-var-redaction.md) lets an organization redact runner environment variables, with a known identity mode or a custom list. Attestations also store personal data that is not in environment variables. They store the name and email of the author of the head commit. They also store the logins of the author and the reviewers of the pull request or merge request (PR/MR). This spec replaces the known identity mode with one on/off PII redaction setting. It supersedes R-001, R-004, R-005, and D-003 of Spec issue-3841, and its compatibility constraint. The setting covers the known identity variables, the commit author, and the PR/MR logins. The env var redaction setting becomes a list of more variables to redact, and the list adds to PII redaction. Organizations that use the known identity mode move to PII redaction. The CLI applies the redaction, and the control plane rejects a push that does not obey the settings.

## Problem

- An organization that turns on env var redaction for GDPR reasons still stores personal data in each attestation:
  - the author name and email of the head commit.
  - the author login and the reviewer logins in the PR info material, which the CLI records for each PR/MR.
- No setting hides these values today. They are not environment variables, so the setting of #3841 does not apply to them.
- The custom mode of #3841 replaces the known identity list. An organization cannot hide the known identity variables and some variables of its own at the same time.

## Goals and Non-Goals

- Goal: an organization admin turns on one setting to hide the known personal data in new attestations. All other runner, commit, and PR/MR details stay.
- In scope: the change to the env var redaction setting of #3841 (R-002, R-003). It changes the same setting, and the setting must stay one control for personal data.
- In scope: push enforcement (R-006). It could ship after the CLI part, but the ticket asks for it, as #3841 did.
- Non-goal: redact attestations that are already stored. The CLI signs each attestation, and a stored attestation does not change.
- Non-goal: names and emails in the commit message, for example in `Signed-off-by` and `Co-authored-by` trailers. The ticket names only the commit author and the PR/MR people, and free text needs a different mechanism. Follow-up: a new issue, if an organization asks for it.
- Non-goal: redaction of other materials or annotations. The user or the contract selects what they contain.

## Requirements

### R-001: PII redaction setting
An organization admin MUST be able to turn PII redaction on and off. The organization details MUST show the value. The default is off. When the setting is on, it redacts the known identity variables of [Spec issue-3841](issue-3841-runner-env-var-redaction.md) (R-004 and D-001 there). It also redacts the commit author (R-004) and the PR/MR identities (R-005).
- Done when: `chainloop org update --pii-redaction=true` turns it on, and the organization details show it.

### R-002: Redacted env var list adds to PII redaction
The env var redaction setting MUST be only a list of variable names, with no mode. An admin MUST be able to set the list and to clear it. The list MUST redact its variables in addition to the variables of PII redaction.
- Done when: an organization with PII redaction on and the list `MY_OWNER` gets `[REDACTED]` for `GITHUB_ACTOR` and for `MY_OWNER`, and `--redacted-env-var ""` clears the list.

### R-003: Move from the known identity mode
The release MUST move each organization with the known identity mode to PII redaction on and no list. An organization with the custom mode MUST keep its list, with PII redaction off. The API and the CLI MUST NOT accept the modes any more.
- Done when: after the upgrade, an organization that had the known identity mode shows PII redaction enabled and no redacted env vars.

### R-004: Commit author redaction
When PII redaction is on, the head commit of a new attestation MUST store `[REDACTED]` as the author name. It MUST also store `[REDACTED]` as the author email, when the email is not empty. All other commit details MUST stay the same: hash, message, date, remotes, signature, and the platform verification result.
- Done when: an attestation in a git repository has the commit hash and `[REDACTED]` as author name and email.

### R-005: PR/MR identity redaction
When PII redaction is on, each PR info material that the CLI records MUST store `[REDACTED]` as the author login. It MUST also store `[REDACTED]` as the login of each reviewer. The material MUST keep the account type (user or bot), the requested flag, the review status, and the other PR/MR fields. This applies to the material that the CLI collects in a pull request. It also applies to a PR info material that a user adds.
- Done when: a GitHub pull request has one approving reviewer. The PR info material has `[REDACTED]` for the author and the reviewer, and the reviewer keeps the status `APPROVED`.

### R-006: Push enforcement
The control plane MUST reject an attestation in these cases:
- a variable that the settings redact (R-001, R-002) has a value that is not empty and not `[REDACTED]`. This is the check of #3841, with the new list.
- PII redaction is on, and the head commit has an author name or email that is not empty and not `[REDACTED]`.
- PII redaction is on, and the attestation has a PR info material without the redaction marker (D-002).

The check uses the settings at push time.

The error MUST name the fields. It MUST tell the user to update the CLI, or to run the attestation again if the setting changed during the run.
- Done when: a CLI without this feature pushes an attestation in a pull request, in an organization with PII redaction on. The push fails.

## Constraints

- Compatibility: the API replaces the env var redaction mode and list of #3841 with a plain list (R-002, R-003). No API client other than the Chainloop CLI uses the setting, so the modes have no deprecation period. A released CLI gets only the resolved list from `attestation init`, so it continues to redact. The PR info material stays valid for its existing schema.
- The settings are independent from the setting that drops all runner variables. All of them can be on at the same time.
- Public repository: no internal links, and no customer or user information.

## Proposal

The organization details show PII redaction and the redacted env vars. `--redacted-env-var NAME`, which an admin can give more than once, sets the list of the organization. An empty value clears it.

The release has a data migration. It sets PII redaction on, and clears the env var setting, for each organization with the known identity mode (D-004). It keeps the list of each organization with the custom mode.

The CLI gets the settings from the control plane in the response of `attestation init`. The response has the resolved list of variables to redact, as in #3841, and the PII redaction value. Thus an older CLI still redacts the known identity variables. The CLI keeps the values in the local attestation state.

The CLI reads the head commit and verifies its signature with the platform first. Then it replaces the author name and email before it writes the state. Thus the real values do not go to the state, the signed attestation, or the control plane.

The CLI replaces the logins in each PR info material before it computes the digest and uploads the material. It then adds the redaction marker to the material in the attestation. The marker is an annotation of the material, and only the CLI sets it. The redaction is in the CLI step that records a PR info material. Thus it covers the collected material and a material that a user adds.

At push, the control plane runs the new check next to the env var redaction check (follows D-002 of [Spec issue-3841](issue-3841-runner-env-var-redaction.md)). Thus it runs before the upload of the attestation bundle, and again when the control plane saves the attestation. The commit author is in the signed attestation, so the control plane checks the values. For a PR info material, it checks the marker (D-002).

Policies that the CLI or the control plane evaluates see the redacted values.

```mermaid
sequenceDiagram
    participant A as Org admin
    participant CLI as CLI in CI runner
    participant CAS as CAS
    participant CP as Control plane
    A->>CP: org update --pii-redaction=true
    CLI->>CP: attestation init
    CP-->>CLI: Env vars to redact and PII redaction (with the other org settings)
    CLI->>CLI: Replace env var values, read head commit, verify it, replace author
    CLI->>CLI: Collect PR info, replace author and reviewer logins
    CLI->>CAS: Upload redacted PR info material
    CLI->>CLI: Add redaction marker to the material
    CLI->>CP: attestation push (signed)
    CP->>CP: Check env vars and commit author are [REDACTED] or empty, and PR info has the marker
    CP-->>CLI: Stored, or rejected with the names of the fields
```

## Decision Record

### D-001: One PII redaction setting replaces the known identity mode
PII redaction is one on/off organization setting for all the personal data that Chainloop knows about. The env var redaction setting keeps only a list of variable names, which adds to it.
- Why: the known identity mode and the commit and PR/MR redaction have the same goal. With one setting, an admin turns on one control to hide people. The redacted env var list then adds variables of the organization, which the custom mode of #3841 cannot do with the known identity list.
- Alternatives considered:
  - A separate on/off setting for the commit author and the PR/MR logins, next to the env var modes. An admin turns on two settings for one goal. Also, the custom mode still replaces the known identity list.
  - The known identity mode also redacts the commit author and the PR/MR logins. The custom mode then cannot redact them. Also, the name "env var redaction" no longer says what the setting does.
- Source: drafting

### D-002: The control plane checks a redaction marker on the PR info material
The CLI adds a marker to each PR info material that it redacted. At push, the control plane rejects a PR info material without the marker. It does not read the content of the material.
- Why: with a CAS backend that is not inline, the control plane sees only the digest of the material. The marker catches an older CLI, which is the threat of #3841, with no CAS read at push. A modified client can add a false marker, but such a client can also forge other data that the control plane does not check.
- Alternatives considered:
  - The control plane downloads the material from the CAS at push and checks each login. This is a full check. But each push in a pull request then depends on a read from the CAS backend.
  - No push check for PR info, and a minimum CLI version in the release notes: nothing stops an older CLI.
- Source: drafting

### D-003: Redacted identities become `[REDACTED]`, not a pseudonym
Each redacted value stores the same text, `[REDACTED]`: the commit author name and email, and each PR/MR login.
- Why: the ticket asks for `[REDACTED]`, as for env vars. A hash of a public login or a known email is easy to reverse, so it does not hide the personal data.
- Alternatives considered:
  - A stable hash for each identity: policies can still compare people, for example "the approver is not the author". But a reader can reverse the hash from the list of public logins.
- Source: drafting

### D-004: Organizations with the known identity mode move to PII redaction on
The migration turns on PII redaction for each organization with the known identity mode. Thus these organizations also get commit and PR/MR redaction, and its push check.
- Why: the admin of such an organization turned on redaction to hide personal data. The known identity mode no longer exists, and PII redaction is its replacement.
- Alternatives considered:
  - Move these organizations to a redacted env var list of the known identity variables, with PII redaction off. Nothing changes for them. But they do not get commit and PR/MR redaction until an admin turns it on. Also, their list does not get later identity marks.
- Source: drafting

## Open Questions

No open questions.

## Risks

| Risk | Mitigation |
|------|------------|
| A policy that compares people, for example "the approver is not the PR author", cannot tell them apart. | The account type and the review status stay. The organization admin turns on the setting and accepts the effect. The documentation of the setting says so. |
| Pipelines with an older CLI fail at push in organizations with PII redaction. After the upgrade, this includes the organizations that had the known identity mode (D-004). | The error names the fields and tells the user to update the CLI. The release notes give the minimum CLI version and name the migration. |
| For all organizations, an older CLI shows no redaction in the organization details, because it cannot read PII redaction or the new list. | The release notes say so. The redaction itself still applies. |
| An admin changes the setting while an attestation is in progress. | The same as in #3841: the push fails with the error from R-006, and a new run of the pipeline uses the new setting. |
