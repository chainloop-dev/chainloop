---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3825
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

# Spec issue-3825: Attestation progress events

## Summary

While an attestation is in progress, the control plane knows only that its workflow run is initialized. This spec adds run events: short, timestamped entries that the CLI records on each action of the attestation. The control plane keeps them with the run. `chainloop workflow run describe` uses them to show the evidence that is in, the evidence that is missing, and the policy results so far. A second milestone adds `chainloop attestation event`. With it, a pipeline can record its own steps, for example a security scan. Run events are operational progress data. They are not part of the signed attestation, and they are not an audit trail.

## Problem

- The control plane has no readable record of an attestation in progress. Local state, the default, never reaches it. Remote state is encrypted at rest with a key from the token of the CI job, so only that job can read it.
- So no API client can show which evidence is in, which evidence is missing, or how the policies went. The CLI and the UI show only "initialized" until the push.
- A user who watches a long pipeline, or who debugs a stuck or failed run, must read the CI logs.
- A pipeline cannot show its own steps (a scan, a test suite, a wait for approval) next to the attestation. The ticket does not name this gap. See the "In scope" line.

## Goals and Non-Goals

- Goal: a user sees the progress of a run in progress from the CLI, with no access to the CI logs.
- Goal: a pipeline can add its own steps to the timeline of its run.
- Non-goal: build the UI view. This spec describes what the UI shows. The UI is in a different repository. Follow-up: a ticket in the UI repository.
- Non-goal: `chainloop attestation status` reads progress from the control plane. Remote state already lets the command run from a different machine or CI step.
- Non-goal: expire runs on inactivity instead of on creation time. Expiry does not change. Follow-up: a ticket if a team asks for it.
- Non-goal: an audit-grade record of a run. Run events are unsigned, ~~deletable after the retention period,~~ kept for the life of the run (R-014), and readable by run viewers. The signed attestation and the existing audit log stay the audit record.
- Non-goal: send run events to the audit log, the event bus, or a SIEM. The volume is high, and the ticket does not ask for it.
- Non-goal: identify the caller on each event. The attestation already records who authenticated, and all events of a run come from the same attestation.
- ~~Non-goal: custom attributes on custom events. A custom event has a key, a status, and a message only.~~ Superseded by D-015: an event can also have progress values, and today only custom events accept them (R-015).
- Non-goal: streaming or push updates. The control plane rejects streaming calls, so clients poll.
- In scope: the custom event command (R-009). It can ship after the automatic events, but it uses the same event model. One spec decides that model once, so that the custom events fit it.

## Requirements

### ~~R-001: Automatic events for every attestation~~
Superseded by R-010.

~~The CLI MUST record a run event at each action of the attestation, with no new flags, in local and remote state modes. The actions are:~~
- ~~the start of the attestation, at the end of `init`, with the results of the attestation policies of `init`~~
- ~~each material that a collector adds at `init`~~
- ~~each `add` that succeeds or fails. An `add` that expands an archive into more than 20 materials records one summary event and the event of the archive file (see Proposal).~~
- ~~the `push`, before the control plane stores the attestation. It has the results of all attestation policies of the run, from `init` and from `push`. The event fails when a policy gate blocks the push. The control plane stores a blocked push as today, and then closes the attestation (R-006).~~
- ~~Done when: the run of a regular attestation (init, three adds, push) has the events of the Appendix example.~~

### R-002: Event recording never breaks the attestation
A failure to record an event MUST NOT fail or stop the attestation. Each call has a timeout of 2 seconds. When the control plane does not know the call, the CLI stops sending events for the rest of the command, with no warning.
- Done when: an attestation against a control plane that rejects or does not support events completes with the same result as today.

### ~~R-003: Read the events of a run~~
Superseded by R-011.

~~The control plane MUST return the events of a run, oldest first. It uses the same permissions as the run view. A caller can ask only for events newer than one that it already has, so the UI follow-up needs no later control plane change.~~

### R-004: Describe a run in progress
For a run in progress, `chainloop workflow run describe` MUST show:
- that the run is in progress, and the elapsed time
- each contract material as required or optional, and as provided or missing
- the materials that are not in the contract
- the policy results so far: passed, violated, and skipped
- the timeline, with the events of one key grouped into one step with its duration

It labels the material and policy data as reported progress. For a finished run, the materials and policy results come from the signed attestation, as today. The timeline shows as history. When the control plane cannot return events, for example an older control plane, `describe` MUST show the run as today and MUST NOT fail.
- Done when: a run with a failed `add` shows that material as missing, with the error, until a later `add` of it succeeds.

### R-005: Only safe data in automatic events
An automatic event MUST contain only names, types, statuses, counts, digests, timestamps, and the error text of a failed action. It also holds the material value that `attestation status` shows, cut to 256 characters. That is the text of a string material, and the reference or file name of other materials. It MUST NOT contain environment variables, annotations, commit data, file content, policy arguments, or raw policy input and output.

### R-006: The run closes its timeline
The control plane MUST record the closing event of the attestation when it stores, cancels, or expires the run. The status is succeeded on store, with the attestation digest and no message. On `attestation reset`, it is canceled for a cancellation and failed for a failure, with the reset reason as the message, cut to 1 KB. It is failed on expiry, with the message "expired". The CLI never records it. It writes the event in the same place as the change of run status. It MUST accept new events for a run only while the run is in progress.
- Done when: the last event of each finished run agrees with the status of the run, also for an expired run.

### ~~R-007: Retention~~
Superseded by R-014.

~~The control plane MUST delete run events that are older than a retention period. The default is 90 days. An operator can change it in the control plane configuration. The age comes from the time of each event. The run and its attestation stay. A periodic job deletes the events, with the same pattern as the run expiry job.~~

### R-008: Limits
The control plane MUST reject an event that goes past a limit. The limits are 1,000 events for each run, 64 characters for a custom key, and 1 KB for a message. The CLI builds automatic keys from material names that the contract already accepts, so the custom key limit does not apply to them. Each field of an event also has a bound (D-010). Any key has at most 128 characters, and each attribute text at most 256 characters. Each list of policy names has at most 100 names of 256 characters. The CLI cuts a list of policy names to 100 before it sends it, and the policy counts stay complete. The CLI cuts a message to 1 KB before it sends it, so the error text of a failed action is not lost. When the control plane rejects an event, the CLI shows a warning and continues (R-002).

### ~~R-009: Custom events~~
Superseded by R-012.

~~`chainloop attestation event <key> --status <status> --message <text>` MUST record a custom event on the run of the attestation in progress. The status is started, succeeded, failed, or canceled. The command finds the run in the same way as the other attestation commands. A custom key MUST use the format of annotation names: letters, digits, `_`, and `-`. A custom key cannot hold a dot, so it never matches an automatic `chainloop.` key. When the command cannot record the event, for example against an older control plane, it shows a warning and exits with success. A progress signal never breaks a pipeline.~~

### R-010: Automatic events for every attestation
Supersedes R-001. The CLI MUST record a run event at each action of the attestation, with no new flags, in local and remote state modes. The CLI records no event for the `push`. The closing event of the store shows it, and the signed attestation holds its policy results (D-011). The actions are:
- the start of the attestation, at the end of `init`, with the results of the attestation policies of `init`
- each material that a collector adds at `init`
- each `add` that succeeds or fails. An `add` that expands an archive into more than 20 materials records one summary event and the event of the archive file (see Proposal).
- Done when: the run of a regular attestation (init, three adds, push) has the events of the Appendix example, with no `chainloop.push` event.

### R-011: Read the progress and the events of a run
Supersedes R-003. A read call next to the run view MUST return the events of a run, oldest first. It has the permissions of the run view. For a run in progress, the call MUST also return the progress of the run. The progress has one row for each expected material, with its requirement and its status: missing, provided, or failed. It also has the required counts and the attestation policy results of `init`. The control plane builds the progress, so that the CLI, the UI, and other tools show it with no logic of their own (D-012). The expected materials are the ones that `init` resolves, from the contract and its policy groups. The start event lists them. A run whose start event has no list uses the materials of its contract.
- Done when: a material that a policy group requires shows as missing until it is added. A failed `add` after a successful one keeps the material as provided, with the error.

### ~~R-012: Custom events~~
Superseded by R-013.

~~Supersedes R-009. `chainloop attestation event --name <key> --status <status> --message <text>` MUST record a custom event on the run of the attestation in progress. The command takes the key with the `--name` flag, not as a positional argument, as `chainloop attestation add --name` does. The status is started, succeeded, failed, or canceled. The command finds the run in the same way as the other attestation commands. A custom key MUST use the format of annotation names: letters, digits, `_`, and `-`. A custom key cannot hold a dot, so it never matches an automatic `chainloop.` key. When the command cannot record the event, it shows a warning and exits with success. This also applies to a wrong call, for example a missing `--name`, and to an older control plane. A progress signal never breaks a pipeline.~~
- ~~Done when: `chainloop attestation event --name sast-scan --status started` between `init` and `push` shows the step in `describe`. Each failure shows a warning, and the command exits with 0.~~

### ~~R-013: Custom events, with a skipped status~~
Superseded by R-016.

~~Supersedes R-012. `chainloop attestation event --name <key> --status <status> --message <text>` MUST record a custom event on the run of the attestation in progress. The command takes the key with the `--name` flag, not as a positional argument, as `chainloop attestation add --name` does. The status is started, succeeded, failed, canceled, or skipped. Skipped is a step that did not run, for example a scan with no target. Only custom events accept the skipped status (D-013). The command finds the run in the same way as the other attestation commands. A custom key MUST use the format of annotation names: letters, digits, `_`, and `-`. A custom key cannot hold a dot, so it never matches an automatic `chainloop.` key. When the command cannot record the event, it shows a warning and exits with success. This also applies to a wrong call, for example a missing `--name`, and to an older control plane. A progress signal never breaks a pipeline.~~
- ~~Done when: `chainloop attestation event --name sast-scan --status started` between `init` and `push` shows the step in `describe`. `chainloop attestation event --name dast-scan --status skipped` shows the step as skipped in `describe`. Each failure shows a warning, and the command exits with 0.~~

### R-014: Run events are kept for the life of the run
Supersedes R-007. The control plane MUST keep the events of a run for as long as it keeps the run. It deletes the events only when it deletes the run. No periodic job deletes events, and the control plane configuration has no retention setting (D-014). A configuration that still sets the removed `workflow_run_events_retention` MUST load, so that an upgrade does not break the control plane.
- Done when: the events of a run that finished more than 90 days ago are still returned by the read call (R-011). A control plane with `workflow_run_events_retention` in its configuration starts.

### ~~R-015: Progress values on custom events~~
Superseded by R-017.

~~A custom event MAY have progress values: a current value and a total, for example 240 of 500 commits. `chainloop attestation event --step <key> --current <n> --total <n>` MUST record them in the progress of the event (D-015). The command takes the key with `--step`, which replaced `--name` (R-003 of spec issue-3878). The command needs both flags or neither. A flag with an empty value is a wrong value. The control plane and the CLI MUST reject progress values unless the current value is from 0 to the total, and the total is more than 0. Only custom events accept progress values. A long step reports its progress with repeated `started` events of its key. There is no new status. A wrong value is a wrong call: the command shows a warning, sends nothing, and exits with success (R-013). When the last event of a custom step has progress values, `chainloop workflow run describe` MUST show them on the row of the step as `<current>/<total>`. Below the step, it shows only the last of consecutive progress updates. A progress update is a `started` event with progress values that is not the first event of the step.~~
- ~~Done when: `chainloop attestation event --step classify-commits --status started --current 240 --total 500` shows the step row ``step `classify-commits`  running for 1m20s · 240/500`` in `describe`. `--current 501 --total 500`, or `--current 1` with no `--total`, shows a warning, records nothing, and exits with 0.~~

### R-016: Custom events fail like the other attestation commands
Supersedes R-013. `chainloop attestation event --step <key> --status <status> --message <text>` MUST record a custom event on the run of the attestation in progress. The command takes the key with the `--step` flag (R-003 of spec issue-3878). The status is started, succeeded, failed, canceled, or skipped. Skipped is a step that did not run, for example a scan with no target. Only custom events accept the skipped status (D-013). The command finds the run in the same way as the other attestation commands. A custom key MUST use the format of annotation names: letters, digits, `_`, and `-`, with at most 64 characters. A custom key cannot hold a dot, so it never matches an automatic `chainloop.` key. The command fails in the same way as the other attestation commands (D-016). The CLI MUST check the call before it sends the event: `--step` and `--status` are required flags, a positional argument is an error, and an invalid key or status is an error. When the command cannot record the event, for example with no attestation in progress or against an older control plane, it fails. With `--graceful-exit`, it exits with success, as `init` and `push` do. The best-effort rule of R-002 applies only to the automatic events.
- Done when: `chainloop attestation event --step sast-scan --status started` between `init` and `push` shows the step in `describe`. `chainloop attestation event --step dast-scan --status skipped` shows the step as skipped in `describe`. A call with no `--status`, or with an invalid key, fails before it sends the event. A call that the control plane cannot record fails, and exits with 0 with `--graceful-exit`.

### R-017: Progress values on custom events, checked as a wrong call
Supersedes R-015. A custom event MAY have progress values: a current value and a total, for example 240 of 500 commits. `chainloop attestation event --step <key> --current <n> --total <n>` MUST record them in the progress of the event (D-015). The command takes the key with `--step`, which replaced `--name` (R-003 of spec issue-3878). The command needs both flags or neither. The flags are integers, and a flag with an empty value or a value that is not an integer is a wrong value. The control plane and the CLI MUST reject progress values unless the current value is from 0 to the total, and the total is more than 0. Only custom events accept progress values. A long step reports its progress with repeated `started` events of its key. There is no new status. A wrong value is a wrong call: the command fails before it sends the event, as for an invalid key or status (R-016). When the last event of a custom step has progress values, `chainloop workflow run describe` MUST show them on the row of the step as `<current>/<total>`. Below the step, it shows only the last of consecutive progress updates. A progress update is a `started` event with progress values that is not the first event of the step.
- Done when: `chainloop attestation event --step classify-commits --status started --current 240 --total 500` shows the step row ``step `classify-commits`  running for 1m20s · 240/500`` in `describe`. `--current 501 --total 500`, or `--current 1` with no `--total`, fails before it sends the event.

## Constraints

- Open source: the feature works in the control plane and the CLI alone. It does not need the event bus or any commercial component.
- Compatibility: an older CLI sends no events. Its runs show as today.
- Access: run events add no new permission. The write call needs the permission that storing the attestation of the run needs. The read call needs the permission of the run view (R-003). A run of another organization is not found.

## Proposal

**What the user sees.** A CI job runs `chainloop attestation init`, some `add` commands, and `push`, as today. While the job runs, a user runs `chainloop workflow run describe --id <run>`. The output shows the run as in progress for 5 minutes. Two of two required materials are in, and one material is not in the contract. One policy failed on the SARIF report. The timeline shows `init`, a failed `add` of the SBOM with its error, the next `add` that succeeded, and the image. After the push, the same command shows the signed attestation, as today, with the timeline as history. A pipeline can also run `chainloop attestation event sast-scan --status started`, and later `--status succeeded`. The timeline then shows a step "sast-scan" with its duration.

**Run events.** A run event has these fields:
- a time, set by the control plane when it receives the event
- a source: the CLI or the control plane
- ~~a type: attestation, material, push, or custom~~
- a type: attestation, material, or custom (D-011)
- a key
- ~~a status: started, succeeded, failed, or canceled~~
- a status: started, succeeded, failed, canceled, or skipped. Only custom events can be skipped (D-013).
- an optional message
- typed attributes for its type

The key groups events into a step. `chainloop.attestation` runs from `init` to the end of the run. `chainloop.material.<name>` holds each `add` of one material. A failed `add` with no material name uses the key `chainloop.material`. ~~`chainloop.push` holds the push. A blocked push has the names of the blocking policies, and the message `blocked by policy gates: <names>`.~~ The closing event of the store ends the push (D-011). The policy results go in the event of the action that evaluates them. Material policies go in the material event. The start event holds the attestation policies of `init`. ~~The push event holds all attestation policies of the run.~~ The signed attestation holds the final policy results (D-011). The status describes the step, not the policy result. When the CLI adds a material that has a policy violation, the status is succeeded, and the attributes hold the policy counts. Automatic events that succeed have no message, with one exception. An `add` can expand an archive (an SBOM or SARIF zip or tar) into more than 20 materials. It then records one succeeded event on `chainloop.material.<name>`, with the message "<N> materials from the archive". N counts the expanded materials, not the archive file. With no `--name`, the name is the archive file name without its archive extension (`.zip`, `.tar`, `.tar.gz`, or `.tgz`). The value is the archive file name, and the type is the kind of the `add`. The policy counts are the sum for all the materials, and each violated policy shows once. An archive with 20 materials or fewer records one event for each material. In both cases, the CLI also records one event for the archive file itself, which the CLI keeps as an evidence material. A large archive can have up to 10,000 entries, so one event for each would use up the limit of the run (R-008). The CLI and the UI build the text from the type and the attributes. The Appendix lists the events of a regular attestation.

**CLI.** The attestation commands record events through the new write call of the attestation API. That API already holds the run-scoped authentication of the CI token. Each call is best effort (R-002). The CLI sends each event when the action happens. It does not batch events, so the receive time stays close to the action time. ~~`chainloop workflow run describe` reads the run, its contract, and its events. It builds the list of provided and missing materials from the contract (the run view already returns it) and the material events. So the events are the only new data.~~ `chainloop workflow run describe` shows the progress and the events that the new read call returns (D-012).

**Control plane.** The control plane stores events with the run, in its own database (D-002). It closes the timeline (R-006), ~~deletes old events (R-007),~~ keeps the events for the life of the run (R-014, D-014), and ~~returns events through a new read call (R-003, D-007).~~ It builds the progress of a run in progress and returns it with the events through a new read call (R-011, D-012).

**UI (described, built in a follow-up).** The run page shows the same data as `describe` in place of its spinner. It polls the read call while the run is in progress.

```mermaid
sequenceDiagram
    participant CI as CI job (CLI)
    participant CP as Control plane
    participant U as User (describe or UI)
    CI->>CP: init (creates the run)
    CI-->>CP: event: attestation started, with init policies
    CI-->>CP: event: material added or failed (each add)
    U->>CP: view run + list events
    CP-->>U: in progress: contract, events
    Note over U: provided and missing materials from contract + events
    CI-->>CP: event: push succeeded or failed, with all attestation policies
    CI->>CP: store attestation
    CP->>CP: event: attestation succeeded (closing)
    U->>CP: view run + list events
    CP-->>U: signed attestation + timeline as history
```

Dashed arrows are best effort. A failed event does not stop the attestation. Since D-011, the CLI sends no push event. Since D-012, "list events" also returns the progress.

## Decision Record

### D-001: A separate readable event timeline
Progress is a new list of run events with their own write call. It does not reuse the attestation state, and it is not a single "latest progress" record.
- Why: local state never reaches the control plane. The control plane encrypts remote state with the token of the job, so only the job can read it. A list keeps the history, for example a failed `add` before a good one. A single record loses it.
- Alternatives considered:
  - Read progress from remote state: works only with remote state, and the control plane cannot read it outside the job's requests.
  - One progress record for each run, replaced on each step: no history and no step durations, and the custom events do not fit it.
- Source: drafting

### D-002: Store events with the run, not in the audit log
The control plane stores run events with the run, in the open source control plane.
- Why: the audit log is available only in the commercial platform, and only organization admins can read it. No client can write to it, its delivery can lose events, and it has no retention. Run viewers must read run events, the CI token must write them, and ~~a job must delete them after a period.~~ they must stay with the run and go when it is deleted (R-014, D-014).
- Alternatives considered:
  - Add a run target and client events to the audit log: wrong readers, platform only, and CI volume in a log for compliance.
- Source: drafting

### D-003: Run events are never part of the signed attestation
Automatic and custom events are unsigned, informational data about the run. After the run is stored, the signed attestation is the source of truth for materials and policies.
- Why: the client reports events with no signature, and a send can fail (R-002), so the timeline can have gaps. If events were in the attestation, a progress signal would change the evidence.
- Alternatives considered:
  - Add the timeline to the attestation at push: visible only after the push, and it makes the attestation depend on best-effort data.
- Source: drafting

### D-004: Keyed events, with the time set by the control plane
Each event is one point in time with a key and a status. A step is the group of events with the same key, and its duration comes from their times.
- Why: one append-only list serves automatic steps, repeated `add` commands, and custom steps. A server time gives one order for CI jobs on different machines.
- Alternatives considered:
  - Explicit step objects that a client opens and closes: more state on the server, and a step that a client never closes needs cleanup.
  - Events with no key: no grouping, so no durations.
  - A client time on each event: clocks of CI machines differ.
- Source: drafting

### D-005: The custom event command is in the attestation group
The command (`chainloop attestation event`) records on the run of the attestation in progress.
- Why: only the attestation commands know the run in progress, from the local state or the attestation ID. Only they have the CI token that can write to it. D-003, not the group, keeps the events out of the evidence.
- Alternatives considered:
  - The workflow run group: the user must give the run ID, and the group runs with user tokens.
- Source: drafting

### D-006: Typed attributes for each event type
Each event type has a fixed set of attributes that the control plane checks. They are not a free key-value map.
- Why: the check keeps data that R-005 does not allow out of the events, and clients know which fields to show. A new event type needs an API change.
- Alternatives considered:
  - A free JSON map: no API change for new types, but no check of the content.
- Source: drafting

### ~~D-007: A separate read call for events~~
Superseded by D-012.

~~The run read API gets a new call for the events of a run (R-003). The run view call does not change.~~
- ~~Why: the run view also returns the full attestation. A client that polls every few seconds while a run is in progress must not get the attestation again each time.~~
- ~~Alternatives considered:~~
  - ~~Add the events to the run view: one call, but heavy polling.~~
- ~~Source: drafting~~

### D-008: The limits of R-008 stay as proposed
The limits are 1,000 events for each run, 64 characters for a custom key, and 1 KB for a message.
- Why: this answers an open question of the spec review. A regular attestation records about 10 events, and a large one about 100. So 1,000 leaves space for custom events.
- Alternatives considered:
  - Higher limits: more storage for each run, and no known pipeline needs them.
- Source: drafting

### D-009: The error text of a failed `add` stays in the event
The CLI keeps the error text as the message of the failed event, cut to 1 KB (R-008).
- Why: this answers an open question of the spec review. The error text is the main help to debug a run. Some validation errors can quote a part of the file, and the 1 KB limit caps that.
- Alternatives considered:
  - A fixed error class with no detail: safer, but a user cannot see why the `add` failed.
- Source: drafting

### D-010: A size bound on each field of an event
The control plane rejects an event with a field that goes past its bound (R-008). Any key has at most 128 characters. Each attribute text has at most 256 characters, as the material value. Each list of policy names has at most 100 names of 256 characters.
- Why: before, only the message and the material value had a bound. One authenticated client could then store large data in each of the 1,000 events of a run. The CLI builds automatic keys from material names, which are short in practice. When a key goes past 128 characters, the control plane rejects the event, and the CLI shows a warning (R-002).
- Alternatives considered:
  - A bound on the size of the full event only: one check, but the client cannot see which field goes past it.
- Source: implementation review of #3859

### D-011: No push event, the store closes the step
The CLI records no `chainloop.push` event. The closing event of the store (R-006) is the end of the push for the user. The policy results and the gate result come from the signed attestation, which `describe` and the UI already read for a stored run. The event types are attestation, material, and custom.
- Why: the push event and the closing event described one step, "pushed and stored", in two events. The signed attestation holds the final policy results. A copy in an event can only disagree with it, for example after a retry of the push.
- Alternatives considered:
  - Keep the push event, and show it and the closing event as one line: two events for one step.
  - Copy the policy summary of the attestation to the closing event: a second copy of data that the attestation already has.
- Source: implementation of #3859

### D-012: A separate read call returns the progress and the events
Supersedes D-007. A new call of the run read API returns the events and, for a run in progress, the progress (R-011). The control plane builds the progress. The run view call does not change.
- Why: a client polls while a run is in progress. It gets the progress and the timeline, not the run and its attestation again each time. The run view stays as it is for its other callers. The control plane builds the progress once, so all clients show the same result. No client joins the contract and the events.
- Alternatives considered:
  - A read call for events only, with the progress built by each client (D-007): each client repeats the same join. Also, the CLI cannot resolve the policy groups of the contract with a user token.
  - Add the progress and the events to the run view: one call, but every caller of the run view gets the events.
- Source: implementation review of #3859

### D-013: The skipped status is for custom events only
A custom event can have the status skipped (R-013). The control plane rejects an automatic event with the status skipped. `describe` shows a skipped step with its own symbol.
- Why: a pipeline often has steps that do not run, for example a scan with no target or a cached test suite. Before, the pipeline had to show such a step as succeeded or canceled, which is not true. The automatic events show actions of the CLI, which always run, so for them a skipped status has no meaning.
- Alternatives considered:
  - A new event type for skipped steps: the type tells who records the event (D-011), not the result of the step. A skipped step is one step of the timeline, so it shares the key and the type of the other events of the step.
  - Accept skipped for every event type: no automatic event needs it, and the progress logic of the materials would have to handle it.
- Source: implementation of skipped custom events

### D-014: Keep run events for the life of the run
Run events have no retention period. They stay with the run, and they go only when the run goes (R-014). The control plane drops the retention job, its setting, and the `created_at` index that only the job used.
- Why: the timeline of a run, with its failed `add` actions, custom steps, and closing event, is important data about how the run went. It is not only a live progress signal. When the events go after 90 days, the history of a finished run loses its timeline, while the run and its attestation stay.
- Alternatives considered:
  - Keep the retention, with a longer default: the timeline still goes, only later.
  - Keep the retention setting, but turn it off by default: a setting and a job that no deployment needs.
  - A total quota of events, or a policy that deletes old runs: a new mechanism for a growth that runs and attestations already have. The limit for each run (R-008) bounds a run to 1,000 client events, plus the closing event of the control plane (R-006). The events of all runs grow with the number of runs, and this is accepted.
- Source: product decision after #3865

### D-015: Progress is an optional field of every event, and progress updates are `started` events
Supersedes the Non-goal "custom attributes on custom events". A run event has an optional progress, with a current value and a total (R-015). The progress is a field of the event, next to its message, and not one of its typed attributes (D-006). The control plane stores it in its own column. Today only custom events accept a progress. A step reports its progress with repeated `started` events, with no new status.
- Why: some pipeline steps run for minutes to hours, for example a task that classifies thousands of commits. A step with only a start and an end shows no progress between them. Typed values let the CLI and the UI draw a progress bar, and the control plane can check them. A progress is not specific to one event type. As a field of the event, automatic events, for example a large `add`, can get a progress later with no API change. A progress update has the status of the step, which is still running, so `started` is correct. A new status would change the meaning of the status, which describes the step (D-004).
- Alternatives considered:
  - Progress in the custom attributes of the event: only custom events could ever have it, because the attributes of an event match its type.
  - Progress in the message, for example "240/500": no check, and each client must parse the text.
  - A new `progress` status: a second status for a running step, and each client must handle it as `started`.
  - A free key-value map on custom events: no check of the content (D-006).
- Source: PFM-8434

### D-016: The custom event command fails like the other attestation commands
The custom event command checks its flags as the other commands do, and returns its errors as the other attestation commands do (R-016, R-017). A missing flag, a positional argument, or an invalid key, status, or progress fails the command before it sends the event. A failure to record the event also fails the command, and `--graceful-exit` turns it into exit 0. The best-effort rule of R-002 stays for the automatic events of `init` and `add`.
- Why: the user calls the command on purpose, so it is not a side signal of another action. As a warning, a wrong call showed as a log field (`WRN the event was not recorded error="invalid status \"\", ..."`), and the pipeline passed with no step in the timeline. The mistake stayed hidden. An error shows the problem the first time that the pipeline runs, in the same form as the other commands. A pipeline that must never fail on the command can set `--graceful-exit`, as for the other attestation commands.
- Alternatives considered:
  - Keep every failure as a warning (R-013, R-015): the pipeline never breaks, but a mistake that is always wrong stays hidden, and the command behaves unlike the other attestation commands.
  - Fail on a wrong call, and warn when a valid event cannot be recorded: still unlike the other attestation commands, and `--graceful-exit` already gives the best-effort behavior.
- Source: implementation review of #3825

## Open Questions

None.

## Milestones

1. **Automatic progress.** Automatic events (R-001, R-002, R-005, R-006), the read call (R-003), `describe` for runs in progress (R-004), retention (R-007), and limits (R-008). R-010 supersedes R-001, R-011 supersedes R-003, and R-014 supersedes R-007.
2. **Custom events.** `chainloop attestation event` (R-009). R-012 supersedes R-009. R-013 supersedes R-012, and R-016 supersedes R-013. R-015 adds progress values, and R-017 supersedes R-015.

## Risks

| Risk | Mitigation |
|------|------------|
| A failed send leaves a gap, so `describe` shows a material as missing that is in the attestation state. | `describe` labels the data as reported progress. After the run is stored, the signed attestation is the source (D-003). |
| Material values stay in events of runs that never finish. Today the control plane clears their state. | Values are cut to 256 characters ~~and deleted after the retention period~~ and kept with the run, and deleted when the run is deleted (R-014). Run viewers can already read the same values in stored attestations. |
| The error text of a failed `add` quotes part of a file. | The 1 KB message limit (D-009). |
| Event volume grows the database. | The limit for each run ~~and the retention period~~. Accepted (D-014): with no retention period, the events grow with the number of runs, at most 1,000 client events and the closing event for each run, as the runs and their attestations already do. |
| A run with about 1,000 separate `add` commands fills the limit of 1,000 events. The control plane then rejects the later events~~, also the push event~~, and the CLI shows a warning (D-011). | Accepted. The limit applies only to the events of the client. The store and the closing event of the control plane do not depend on events. |
| The start event comes at the end of `init`, so its time is a few seconds after the start of the run. | The run keeps its exact creation time. |
| Superseded by D-011. ~~The push event shows the gate result, not the store result. A retry of the push records it again. A store that fails leaves a succeeded push event on a run in progress.~~ | ~~`describe` uses the latest push event. The closing event of the control plane shows the store (R-006).~~ |

## Appendix: Events of a regular attestation

Contract: `image` (container image, required), `sbom` (CycloneDX, required), and `sast-report` (SARIF, optional). The first `add` of the SBOM fails.

| Time | Source | Type | Key | Status | Message | Attributes |
|------|--------|------|-----|--------|---------|-----------|
| 10:00:02 | cli | attestation | `chainloop.attestation` | started | | contract `build-contract` rev 3, runner GitHub Actions, local state, CLI version, 2 evaluated, 2 passed, 0 violated, 0 skipped |
| 10:02:21 | cli | material | `chainloop.material.sast-report` | succeeded | | SARIF, value `scan.sarif`, digest, in contract, 2 evaluated, 1 passed, 1 violated (`sast-no-critical`), 0 skipped |
| 10:03:10 | cli | material | `chainloop.material.sbom` | failed | invalid CycloneDX document: missing bomFormat | CycloneDX, value `sbom.json` |
| 10:04:05 | cli | material | `chainloop.material.sbom` | succeeded | | CycloneDX, value `sbom.json`, digest, in contract, 2 evaluated, 2 passed, 0 violated, 0 skipped |
| 10:05:40 | cli | material | `chainloop.material.image` | succeeded | | container image, value `ghcr.io/example/app:1.4.2`, digest, in contract, 1 evaluated, 1 passed, 0 violated, 0 skipped |
| ~~10:06:00~~ | ~~cli~~ | ~~push~~ | ~~`chainloop.push`~~ | ~~succeeded~~ | | ~~3 evaluated, 3 passed, 0 violated, 0 skipped~~ |
| 10:06:03 | control plane | attestation | `chainloop.attestation` | succeeded | | attestation digest |

~~When a policy gate blocks the push, the push event is failed, with the blocking policies. The control plane still stores the attestation, so the closing event is succeeded (R-006). Reset and expiry follow R-006.~~

Since D-011, the CLI records no push event (struck-through row). When a policy gate blocks the push, the control plane still stores the attestation, so the closing event is succeeded (R-006). The signed attestation shows the block. Reset and expiry follow R-006.
