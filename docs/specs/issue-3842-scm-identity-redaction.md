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

# Spec issue-3842: Redaction of source control identities

## Summary

[Spec issue-3841](issue-3841-runner-env-var-redaction.md) lets an organization redact the runner environment variables that identify a person. Attestations also store the name and email of the author of the head commit. They also store the logins of the author and the reviewers of the pull request or merge request (PR/MR). This spec adds an on/off organization setting that replaces those values with `[REDACTED]` in new attestations. The CLI applies the redaction, and the control plane rejects a push that does not obey the setting.

## Problem

- An organization that turns on env var redaction for GDPR reasons still stores personal data in each attestation:
  - the author name and email of the head commit.
  - the author login and the reviewer logins in the PR info material, which the CLI records for each pull request or merge request.
- No setting hides these values today. They are not environment variables, so the setting of #3841 does not apply to them.

## Goals and Non-Goals

- Goal: an organization admin can hide the commit author and the PR/MR identities in new attestations, and keep all other commit and PR/MR details.
- In scope: push enforcement (R-004). It could ship after the CLI part, but the ticket asks for it, as #3841 did.
- Non-goal: redact attestations that are already stored. The CLI signs each attestation, and a stored attestation does not change.
- Non-goal: names and emails in the commit message, for example in `Signed-off-by` and `Co-authored-by` trailers. The ticket names only the commit author and the PR/MR people, and free text needs a different mechanism. Follow-up: a new issue, if an organization asks for it.
- Non-goal: redaction of other materials or annotations. The user or the contract selects what they contain.

## Requirements

### R-001: Organization setting
An organization admin MUST be able to turn source control identity redaction on and off. The organization details MUST show the value. The default is off.
- Done when: `chainloop org update --scm-identity-redaction=true` turns it on, and the organization details show it.

### R-002: Commit author redaction
When the setting is on, the head commit of a new attestation MUST store `[REDACTED]` as the author name. It MUST also store `[REDACTED]` as the author email, when the email is not empty. All other commit details MUST stay the same: hash, message, date, remotes, signature, and the platform verification result.
- Done when: an attestation in a git repository has the commit hash and `[REDACTED]` as author name and email.

### R-003: PR/MR identity redaction
When the setting is on, each PR info material that the CLI records MUST store `[REDACTED]` as the author login. It MUST also store `[REDACTED]` as the login of each reviewer. The material MUST keep the account type (user or bot), the requested flag, the review status, and the other PR/MR fields. This applies to the material that the CLI collects in a pull request. It also applies to a PR info material that a user adds.
- Done when: a GitHub pull request has one approving reviewer. The PR info material has `[REDACTED]` for the author and the reviewer, and the reviewer keeps the status `APPROVED`.

### R-004: Push enforcement
When the setting is on at push time, the control plane MUST reject an attestation in these cases:
- the head commit has an author name or email that is not empty and not `[REDACTED]`.
- the attestation has a PR info material without the redaction marker (D-002).

The error MUST name the fields. It MUST tell the user to update the CLI, or to run the attestation again if the setting changed during the run.
- Done when: a CLI without this feature pushes an attestation in a pull request, in an organization with the setting on. The push fails.

## Constraints

- Compatibility: the API change only adds fields. The PR info material stays valid for its existing schema.
- The setting is independent from env var redaction and from the setting that removes all runner variables. All of them can be on at the same time.
- Public repository: no internal links, and no customer or user information.

## Proposal

An organization admin turns the setting on with `chainloop org update --scm-identity-redaction=true`. The organization details show it next to the env var redaction mode.

The CLI gets the setting from the control plane in the response of `attestation init`, as it does for env var redaction. The CLI keeps the value in the local attestation state.

The CLI reads the head commit and verifies its signature with the platform first. Then it replaces the author name and email before it writes the state. Thus the real values do not go to the state, the signed attestation, or the control plane.

The CLI replaces the logins in each PR info material before it computes the digest and uploads the material. It then adds the redaction marker to the material in the attestation. The marker is an annotation of the material. The redaction is in the CLI step that records a PR info material. Thus it covers the collected material and a material that a user adds.

At push, the control plane runs the new check next to the env var redaction check (follows D-002 of [Spec issue-3841](issue-3841-runner-env-var-redaction.md)). Thus it runs before the upload of the attestation bundle, and again when the control plane saves the attestation. The commit author is in the signed attestation, so the control plane checks the values. For a PR info material, it checks the marker (D-002).

Policies that the CLI or the control plane evaluates see the redacted values.

```mermaid
sequenceDiagram
    participant A as Org admin
    participant CLI as CLI in CI runner
    participant CAS as CAS
    participant CP as Control plane
    A->>CP: org update --scm-identity-redaction=true
    CLI->>CP: attestation init
    CP-->>CLI: Redaction settings (with the other org settings)
    CLI->>CLI: Read head commit, verify it, replace author name and email
    CLI->>CLI: Collect PR info, replace author and reviewer logins
    CLI->>CAS: Upload redacted PR info material
    CLI->>CLI: Add redaction marker to the material
    CLI->>CP: attestation push (signed)
    CP->>CP: Check commit author is [REDACTED] or empty, and PR info has the marker
    CP-->>CLI: Stored, or rejected with the names of the fields
```

## Decision Record

### D-001: A separate on/off setting, not part of env var redaction
Source control identity redaction is its own organization setting, with the values on and off.
- Why: the env var modes are lists of variable names. The commit author and the PR/MR logins are not variables, so a custom list has no meaning for them. A separate setting also lets an organization redact one kind of data without the other.
- Alternatives considered:
  - The known identity env var mode also redacts these fields: the custom mode then cannot redact them. Also, the name "env var redaction" no longer says what the setting does.
  - A new value of the env var redaction mode: it mixes two kinds of data in one mode. An organization cannot then use a custom env var list with it.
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
- Why: the ticket asks for `[REDACTED]`, as for env vars. A hash of a public login or a known email is easy to reverse, so it does not remove the personal data.
- Alternatives considered:
  - A stable hash for each identity: policies can still compare people, for example "the approver is not the author". But a reader can reverse the hash from the list of public logins.
- Source: drafting

## Open Questions

No open questions.

## Risks

| Risk | Mitigation |
|------|------------|
| A policy that compares people, for example "the approver is not the PR author", cannot tell them apart. | The account type and the review status stay. The organization admin turns on the setting and accepts the effect. The documentation of the setting says so. |
| An organization turns on the setting, and pipelines with an older CLI fail at push. | The error names the fields and tells the user to update the CLI. The release notes give the minimum CLI version. |
| An admin changes the setting while an attestation is in progress. | The same as in #3841: the push fails with the error from R-004, and a new run of the pipeline uses the new setting. |