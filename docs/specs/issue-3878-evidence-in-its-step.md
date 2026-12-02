---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3878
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

# Spec issue-3878: Evidence in the step that adds it

## Summary

[Spec issue-3825](issue-3825-attestation-progress-events.md) gave each run a timeline of events, and `chainloop attestation event` lets a pipeline record its own steps on it. A step often makes a report and adds it with `chainloop attestation add`. Nothing links that evidence to its step, so the timeline shows it as a separate row after the step. This spec lets an `add` name its step, so that the evidence shows in the step that adds it. The event command names its step with the same `--step` flag. This changes R-013 of spec issue-3825.

## Problem

- The `add` of a report happens inside its step, but the timeline shows it after the step, as a separate row.
- The end event of the step has nothing useful to say. A message such as "report added" repeats the evidence row. With no end message, the row of the step loses its started message.
- The policy results of the report are on a row that has no link to the step.
- `--name` is the key of a step on `event`, and the name of a material on `add`. So one flag has two meanings, and `add` has no free word for its step.

## Goals and Non-Goals

- Goal: the evidence that a step adds shows in that step in `describe`. The run events hold what the UI needs to show it in the same way.
- Non-goal: build the UI view. The UI is in a different repository. The Proposal describes what it shows. Follow-up: a ticket in the UI repository.
- Non-goal: set the step of an `add` from an environment variable. A value that stays set in a job links later `add` commands to the wrong step.
- Non-goal: add the policy results of the materials of a step to the row of the step. The material rows in the step show them.
- Non-goal: record the step of a material in the signed attestation. The step is progress data, as all run events (D-003 of spec issue-3825).
- Non-goal: link the materials that collectors add at `init` to a step. No custom step is open at `init`.
- In scope: the event command takes its step key with `--step` (R-003). The ticket names it. Also, `add --step` must use the same word as the command that opens the step. So the two ship together.

## Requirements

### R-001: An `add` records its step
`chainloop attestation add --step <key>` MUST record the key of a custom step on each material event of the `add`. This includes a failed `add` and the summary event of a large archive. The step has the format of a custom key: letters, digits, `_`, and `-` (R-013 of spec issue-3825). It has at most 64 characters (R-008 of spec issue-3825). The material event keeps its `chainloop.material.<name>` key, so the progress of the run does not change (R-011 of spec issue-3825). A `--step` problem MUST NOT fail the `add`. For a value with a wrong format or over 64 characters, the CLI shows a warning and records the event with no step. The control plane MUST reject a material event with a step that is not a valid custom key. This is the same as for the other limits (R-008 of spec issue-3825).
- Done when: `add --step sast-scan` records `sast-scan` on its material event, also when the `add` fails. An `add` with a step of 65 characters adds the material, shows a warning, and records the material event with no step.

### R-002: `describe` shows the evidence in its step
`chainloop workflow run describe` MUST show a material in the custom step that its event names, in time order with the events of the step. A material shows as a top-level row, as today, when no custom event has the key of its step. The events of one material can have different steps. Then the material shows in the step of the event that its row shows. That is the last `add` that succeeded, else the last event.
- Done when: in `describe`, the material of `add --name sast-report --step sast-scan` shows in the `sast-scan` step, between the started and the succeeded events of the step.

### R-003: The event command names its step with `--step`
`chainloop attestation event --step <key> --status <status> --message <text>` MUST record a custom event, with the behavior of R-013 of spec issue-3825. The command takes the key with `--step`, and has no `--name` flag (D-002). A call with `--name` fails as an unknown flag, with a non-zero exit.
- Done when: `chainloop attestation event --step sast-scan --status started` shows the step in `describe`. `--name sast-scan` fails with an unknown flag error.

## Constraints

- Compatibility: an older control plane does not know the step. It stores the material event without it, and the material shows as a top-level row.
- Compatibility: an older CLI sends no step. Its runs show as today.
- Data: the step is a key that the user chooses. R-005 of spec issue-3825 allows names in automatic events, and the step is the name of a step, so it is allowed data.

## Proposal

**What the user does and sees.** A pipeline step runs `chainloop attestation event --step sast-scan --status started --message "Scanning 14 changed files"`. It then runs the scan and adds its report with `chainloop attestation add --name sast-report --value report.json --step sast-scan`. At the end it runs `chainloop attestation event --step sast-scan --status succeeded`. In `describe`, the `sast-scan` step has three rows. The first is the started event with its message. The second is the added evidence `sast-report`, with its type, value, and policy results. The last is the succeeded event.

**Event model.** The material attributes of a run event get an optional step. It is a typed attribute, as in D-006 of spec issue-3825. Each client groups the events by key, as today. Then it moves each material row into the custom step with the key that the material names. No database change is necessary, because the control plane stores the attributes as a document.

**UI (described, built in a follow-up).** The run page nests the material in its step in the same way. The row of a step shows the latest message of the step that is not empty. So the "Scanning" message stays visible after the step ends.

```mermaid
sequenceDiagram
    participant CI as CI job (CLI)
    participant CP as Control plane
    participant U as User (describe or UI)
    CI-->>CP: event: custom, key sast-scan, started
    CI->>CI: run the scan
    CI-->>CP: event: material, key chainloop.material.sast-report, step sast-scan
    CI-->>CP: event: custom, key sast-scan, succeeded
    U->>CP: list events
    CP-->>U: events, oldest first
    Note over U: group by key, then put each material in the step that it names
```

Dashed arrows are best effort. A failed event does not stop the attestation.

## Decision Record

### D-001: The `add` names its step, and does not end it
An `add` links to a step only through its `--step` flag. The CLI does not link an `add` to the custom step that is open. An `add` never ends a step. Follows D-004 of spec issue-3825.
- Why: the link has no state, as the keyed events of D-004. So parallel steps and steps that never end show correctly. A step can have more than one material, and a scan can fail after it adds its report. So only the events of the key of the step give its status.
- Alternatives considered:
  - Link each `add` to the custom step that is open in the attestation state: no script change, but the link is hidden. It is wrong for parallel steps and for a step that never ends, and remote state must keep the open step.
  - The `add` ends the step: wrong for a step with more than one material. Also, the status of a material becomes the status of the step.
- Source: drafting

### D-002: `--step` replaces `--name` on the event command, with no alias
Replaces the flag name of R-013 of spec issue-3825. No hidden `--name` flag stays.
- Why: the key of a custom event is the name of its step, and `add --step` refers to it (R-001). One word for one thing keeps the scripts clear. The command shipped a short time before, and no known pipeline uses `--name`. So a hidden flag that only warns has no user, and a failed call shows a wrong script at once.
- Alternatives considered:
  - Keep `--name`: two flag names for the same key, `event --name X` and `add --step X`.
  - `--step` with `--name` as a hidden alias: old scripts keep their events, but the command keeps two names.
  - A hidden `--name` that only shows a warning and exits with 0: no known pipeline uses `--name`, so the flag has no user.
- Source: drafting

## Open Questions

None.

## Risks

| Risk | Mitigation |
|------|------------|
| A pipeline that uses `event --name` from an earlier release fails. | No known pipeline uses it. The release notes name the change. |
| A step key with a typo shows the material as a top-level row. | Accepted. The material is still in the timeline and in the progress. |
