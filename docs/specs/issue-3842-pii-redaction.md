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

[Spec issue-3841](issue-3841-runner-env-var-redaction.md) lets an organization redact runner environment variables, with a known identity mode or a custom list. Attestations also store personal data that is not in environment variables. They store the name and email of the author of the head commit. They also store the logins of the author and the reviewers of the pull request or merge request (PR/MR). This spec replaces the known identity mode with one on/off PII redaction setting. It supersedes R-001, R-004, R-005, and D-003 of Spec issue-3841, and its compatibility constraint. The setting covers the known identity variables, the commit author, and the PR/MR logins. The env var redaction setting becomes a list of more variables to redact, and the list adds to PII redaction. Organizations that use the known identity mode move to PII redaction. The CLI applies the redaction. The control plane rejects a push with a variable in clear. For a commit author or PR/MR login in clear, this release logs a warning, and a later release rejects the push. A hash of the commit author email, outside the signed attestation, keeps the count of the commit authors of an organization.

## Problem

- An organization that turns on env var redaction for GDPR reasons still stores personal data in each attestation:
  - the author name and email of the head commit.
  - the author login and the reviewer logins in the PR info material, which the CLI records for each PR/MR.
- No setting hides these values today. They are not environment variables, so the setting of #3841 does not apply to them.
- The custom mode of #3841 replaces the known identity list. An organization cannot hide the known identity variables and some variables of its own at the same time.

## Goals and Non-Goals

- Goal: an organization admin turns on one setting to hide the known personal data in new attestations. All other runner, commit, and PR/MR details stay.
- In scope: the change to the env var redaction setting of #3841 (R-002, R-003). It changes the same setting, and the setting must stay one control for personal data.
- In scope: the push check (R-006). It could ship after the CLI part, but the ticket asks for it, as #3841 did.
- In scope: the commit author hash (R-007, D-005). The ticket does not name it, but the first version cannot ship without it: the redaction makes the usage count of the commit authors wrong.
- Non-goal: redact attestations that are already stored. The CLI signs each attestation, and a stored attestation does not change.
- Non-goal: names and emails in the commit message, for example in `Signed-off-by` and `Co-authored-by` trailers. The ticket names only the commit author and the PR/MR people, and free text needs a different mechanism. Follow-up: a new issue, if an organization asks for it.
- Non-goal: redaction of other materials or annotations. The user or the contract selects what they contain.
- Non-goal: the change of the usage count outside this repository so that it reads the commit author hash (R-007). Follow-up: an issue in the repository of the usage count.
- Non-goal: rejection of a push with a commit author or a PR/MR login in clear (R-006). Follow-up: a later release, after the warnings stop for the organizations that the migration moves.
- Non-goal: an API to delete the commit author hash, and its retention period. The legal owners of the privacy notice and the data processing agreement decide them. Follow-up: a new issue after their decision.

## Requirements

### R-001: PII redaction setting
An organization admin MUST be able to turn PII redaction on and off. The organization details MUST show the value. The default is off. When the setting is on, it redacts the known identity variables of [Spec issue-3841](issue-3841-runner-env-var-redaction.md) (R-004 and D-001 there). It also redacts the commit author (R-004) and the PR/MR logins (R-005).
- Done when: a new organization shows PII redaction disabled. `chainloop org update --pii-redaction=true` turns it on, and the organization details show it.

### R-002: Redacted env var list adds to PII redaction
The env var redaction setting MUST be only a list of variable names, with no mode. An admin MUST be able to set the list and to clear it. The list MUST redact its variables in addition to the variables of PII redaction.
- Done when: an organization with PII redaction on and the list `MY_OWNER` gets `[REDACTED]` for `GITHUB_ACTOR` and for `MY_OWNER`, and `--redacted-env-var ""` clears the list.

### R-003: Move from the known identity mode
The release MUST move each organization with the known identity mode to PII redaction on and no list. An organization with the custom mode MUST keep its list, with PII redaction off. The API and the CLI MUST NOT accept the modes any more.
- Done when: after the upgrade, an organization that had the known identity mode shows PII redaction enabled and no redacted env vars. An organization that had the custom mode shows its list and PII redaction disabled. The update request has no mode field.

### R-004: Commit author redaction
When PII redaction is on, the head commit of a new attestation MUST store `[REDACTED]` as the author name. It MUST also store `[REDACTED]` as the author email, when the email is not empty. All other commit details MUST stay the same: hash, message, date, remotes, signature, and the platform verification result.
- Done when: an attestation in a git repository has the commit hash and `[REDACTED]` as author name and email.

### R-005: PR/MR identity redaction
When PII redaction is on, the CLI MUST change each PR info material that it records. It MUST replace the login of each person with a numbered placeholder: `[REDACTED-0]`, `[REDACTED-1]`, and so on. The author gets the first number, and the reviewers get the next numbers in their order. The same login MUST get the same number in one material. An account of a person with no login MUST get a placeholder with the next number, because the schema requires a login. A bot account MUST keep its login: an account with the type bot, or an author string that ends in `[bot]`. The material MUST keep the account type (user or bot), the requested flag, the review status, and the other PR/MR fields. This applies to the material that the CLI collects in a pull request. It also applies to a PR info material that a user adds.
- Done when: a GitHub pull request has two approving reviewers. The PR info material has `[REDACTED-0]` for the author, and `[REDACTED-1]` and `[REDACTED-2]` for the reviewers, which keep the status `APPROVED`. An author who also reviews gets `[REDACTED-0]` in both places. A pull request from `dependabot[bot]` keeps that login. A PR info material that a user adds with `attestation add` gets the same placeholders.

### R-006: Push check
The settings redact some variables (R-001, R-002). The control plane MUST reject an attestation when such a variable has a value that is not empty and not `[REDACTED]`. This is the check of #3841, with the new list.

When PII redaction is on, the control plane MUST NOT reject the attestation for these cases, and MUST log a warning:
- the head commit has an author name or email that is not empty and not `[REDACTED]`.
- the attestation has a PR info material without the redaction marker (D-002).

The warning MUST name the organization, the workflow run, and the fields. The check uses the settings at push time. The migration turns on PII redaction for organizations whose pipelines run a released CLI, which does not redact these values. The warning keeps those pipelines working until they update the CLI, and a later release rejects these cases.
- Done when: a CLI without this feature pushes an attestation in a pull request, in an organization with PII redaction on. The control plane stores the attestation and logs a warning that names the commit author fields and the PR info material. An attestation with a redacted variable in clear fails the push.

### R-007: Commit author hash for the usage count
This applies when PII redaction is on and the head commit has an author email. The CLI MUST send a hash of the email with the push, outside the signed attestation. The control plane MUST NOT receive the email. It MUST store a value with the workflow run, when PII redaction is on at push. The value is the same for the same email in one organization, and different in different organizations. The email comparison ignores letter case and leading and trailing spaces. The value MUST be in a record that the control plane can change and delete, and never in the attestation.
- Done when: two attestations of the same author in one organization have the same value on their workflow runs, and their attestations show `[REDACTED]`. An attestation of a different author, or of the same author in a different organization, has a different value. The push request has no field that can hold the email.

## Constraints

- Compatibility: the API replaces the env var redaction mode and list of #3841 with a plain list (R-002, R-003). The Chainloop CLI and the platform UI are the only API clients of the setting. Both change for this release, so the modes have no deprecation period. A released CLI gets only the resolved list from `attestation init`, so it continues to redact. The PR info material stays valid for its existing schema.
- The settings are independent from the setting that drops all runner variables. All of them can be on at the same time.
- Usage count: a usage count outside this repository counts the distinct commit authors of each organization. Today it reads the commit author email of each attestation. The redaction must keep a value that this count can use (R-007).
- GDPR: GDPR treats a hash of an email as pseudonymised data, and thus as personal data. The CLI signs each attestation, and a stored attestation does not change. Thus nobody can delete a value in an attestation when a person asks for erasure. The attestation must not hold the personal data that the setting hides (D-003, D-005).
- Public repository: no internal links, and no customer or user information.

## Proposal

The organization details show PII redaction and the redacted env vars. `--redacted-env-var NAME`, which an admin can give more than once, sets the list of the organization. An empty value clears it.

The release has a data migration. It sets PII redaction on, and clears the env var setting, for each organization with the known identity mode (D-004). It keeps the list of each organization with the custom mode.

The CLI gets the settings from the control plane in the response of `attestation init`. The response has the resolved list of variables to redact, as in #3841, and the PII redaction value. Thus an older CLI still redacts the known identity variables. The CLI keeps the values in the local attestation state.

The CLI reads the head commit and verifies its signature with the platform first. Then it computes the SHA-256 hash of the email, in lowercase and with no leading or trailing spaces. It keeps the hash in the attestation state, outside the attestation. Then it replaces the author name and email before it writes the state. Thus the real values do not go to the state, the signed attestation, or the control plane.

At push, the CLI sends the hash next to the signed attestation. The control plane computes a second hash of the organization ID and the received hash, and stores it on the workflow run (D-005). The usage count can then count distinct values. It can also compute the same value from an email that it knows, for example the email of a member of the organization.

The CLI replaces the logins of people in each PR info material with numbered placeholders before it computes the digest and uploads the material (D-003). It then adds the redaction marker to the material in the attestation. The marker is an annotation of the material, and only the CLI sets it. The redaction is in the CLI step that records a PR info material. Thus it covers the collected material and a material that a user adds.

At push, the control plane runs the new check next to the env var redaction check (follows D-002 of [Spec issue-3841](issue-3841-runner-env-var-redaction.md)). Thus it runs before the upload of the attestation bundle, and again when the control plane saves the attestation. The commit author is in the signed attestation, so the control plane checks the values. For a PR info material, it checks the marker (D-002). In this release, the check of the commit author and the PR info logs a warning and does not reject the push (R-006).

Policies that the CLI or the control plane evaluates see the redacted values. A policy that counts the approving reviewers of a PR, or that compares a login with a list of bots, still works.

```mermaid
sequenceDiagram
    participant A as Org admin
    participant CLI as CLI in CI runner
    participant CAS as CAS
    participant CP as Control plane
    A->>CP: org update --pii-redaction=true
    CLI->>CP: attestation init
    CP-->>CLI: Env vars to redact and PII redaction (with the other org settings)
    CLI->>CLI: Replace env var values, read head commit, verify it, hash the email, replace author
    CLI->>CLI: Collect PR info, replace the logins of people with numbered placeholders
    CLI->>CAS: Upload redacted PR info material
    CLI->>CLI: Add redaction marker to the material
    CLI->>CP: attestation push (signed), and the email hash (not signed)
    CP->>CP: Check env vars are [REDACTED] or empty
    CP->>CP: Check commit author is [REDACTED] or empty, and PR info has the marker, else log a warning
    CP->>CP: Store the hash of the org ID and the email hash on the workflow run
    CP-->>CLI: Stored, or rejected with the names of the env vars
```

## Decision Record

### D-001: One PII redaction setting replaces the known identity mode
This decision is the shape of the settings of R-001 and R-002.
- Why: the known identity mode and the commit and PR/MR redaction have the same goal. With one setting, an admin turns on one control to hide people. The redacted env var list then adds variables of the organization, which the custom mode of #3841 cannot do with the known identity list.
- Alternatives considered:
  - A separate on/off setting for the commit author and the PR/MR logins, next to the env var modes. An admin turns on two settings for one goal. Also, the custom mode still replaces the known identity list.
  - The known identity mode also redacts the commit author and the PR/MR logins. The custom mode then cannot redact them. Also, the name "env var redaction" no longer says what the setting does.
- Source: drafting

### D-002: The control plane checks a redaction marker on the PR info material
The CLI adds a marker to each PR info material that it redacted. At push, the control plane checks the marker. R-006 says what happens when it is missing. It does not read the content of the material.
- Why: with a CAS backend that is not inline, the control plane sees only the digest of the material. The marker detects an older CLI, which is the threat of #3841, with no CAS read at push. A modified client can add a false marker, but such a client can also forge other data that the control plane does not check.
- Alternatives considered:
  - The control plane downloads the material from the CAS at push and checks each login. This is a full check. But each push in a pull request then depends on a read from the CAS backend.
  - No push check for PR info, and a minimum CLI version in the release notes: the control plane does not detect an older CLI.
- Source: drafting

### D-003: The attestation keeps placeholders, not pseudonyms
This decision is the form of the redacted values of R-004 and R-005.
- Why: an attestation does not change, so a pseudonym in it, which is personal data, cannot be deleted. A placeholder number has a meaning only in its material. Thus policies that count reviewers, for example a minimum number of approvals, still count them. A bot account is not a person, so its login is not personal data, and policies that allow or require bots still work.
- Alternatives considered:
  - The same `[REDACTED]` for each login: all approving reviewers become one, so a policy that needs two approvals always fails. Policies that match bot logins also fail.
  - A hash of each email and login in the attestation: counts work across attestations. But the hash cannot be deleted, and anyone with a list of public logins or known emails can find the person.
- Source: drafting

### D-004: Organizations with the known identity mode move to PII redaction on
This decision is the move of R-003.
- Why: the admin of such an organization turned on redaction to hide personal data. The known identity mode no longer exists, and PII redaction is its replacement.
- Alternatives considered:
  - Move these organizations to a redacted env var list of the known identity variables, with PII redaction off. Nothing changes for them. But they do not get commit and PR/MR redaction until an admin turns it on. Also, their list does not get later identity marks.
- Source: drafting

### D-005: The commit author hash goes with the push, outside the attestation
The CLI sends a hash of the commit author email next to the signed attestation. The control plane hashes it again with the organization ID, and stores it on the workflow run.
- Why: the usage count needs one stable value for each person (R-007). A value outside the attestation can be deleted after a request for erasure, or after a retention period. The email does not leave the runner. With the organization ID in the stored value, nobody can match a person across organizations. The usage count can compute the same value from the email of an organization member.
- Alternatives considered:
  - The hash in the attestation: the count works with no change outside the CLI. But the hash cannot be deleted (D-003).
  - The control plane adds a secret server key to the hash (HMAC): a person with access to the database cannot test an email. But the usage count needs the same key to compute the value from the email of an organization member. A new key also changes the value of each person, and the count of that month is wrong.
  - A hash with a secret key for each organization: an outsider cannot test an email. But the CLI needs the key, so each user who can run an attestation has it. A new key also changes the value of each person, and the count of that month is wrong.
  - No value: the count of each organization with PII redaction is one.
- Source: drafting


## Open Questions

No open questions.

## Risks

| Risk | Mitigation |
|------|------------|
| A policy that compares people across PRs, for example the same reviewer in two PRs, cannot match them. In one PR, the placeholder numbers keep counts and comparisons. | The organization admin turns on the setting and accepts the effect. The documentation of the setting says so. |
| A person with access to the control plane database, the organization ID, and an email can find out if that email made a commit. | GDPR treats the value as pseudonymised personal data. It is only in the database, never in the attestation, and it can be deleted. The documentation of the setting says that it pseudonymises and does not anonymise. |
| Until the usage count reads the commit author hash, it counts one commit author for each organization with PII redaction. | The follow-up issue of the Non-goals. |
| Until the later release, pipelines with an older CLI store the commit author and the PR/MR logins in clear, in organizations with PII redaction. This includes the organizations that had the known identity mode (D-004). | The control plane logs a warning for each such attestation (R-006). The release notes give the minimum CLI version and name the migration. The later release rejects these pushes. |
| For all organizations, an older CLI shows no redaction in the organization details, because it cannot read PII redaction or the new list. | The release notes say so. The redaction itself still applies. |
| An admin changes the setting while an attestation is in progress. | The push check of R-006 rejects a variable in clear, or logs a warning for the commit author and the PR info. A new run of the pipeline uses the new setting. |
