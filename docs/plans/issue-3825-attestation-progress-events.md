---
owner: migmartri
ticket: https://github.com/chainloop-dev/chainloop/issues/3825
spec: docs/specs/issue-3825-attestation-progress-events.md
skill: br:eng-plan 1.70.0
---

<!--
AGENT INSTRUCTIONS. Keep this comment.

Build only the steps of one milestone, as one PR that cites the milestone and its requirements. Before you add anything that this plan does not name, stop and ask the human. A vague word such as "secure" means the baseline that the product already has.

When a step does not work, stop and tell the human. A change to a requirement or a decision goes in the spec, through br:eng-spec. Do not answer an open question by yourself.

After each change to this plan, run br:eng-ste100 on the changed prose and br:eng-plan --validate on the latest text, before you commit or push.
-->

# Plan issue-3825: Attestation progress events

## Overview

### Today

While an attestation is in progress, `chainloop workflow run describe` shows only that the run is initialized. It says "the attestation crafting process is in progress". Users read the CI logs to see which evidence is in and how the policies went.

### After this plan

`chainloop workflow run describe` on a run in progress shows the elapsed time, and each material of the contract and its policy groups as provided, missing, or failed. It also shows the policy counts so far and a timeline of steps. A pipeline can add its own steps with `chainloop attestation event`. After the push, the same command shows the signed attestation, with the timeline as history.

### How

The CLI records a run event after each attestation action, through a new call in the attestation API. The call is best effort, as other optional CLI calls are. The control plane stores the events in a new table next to the workflow run. It closes the timeline when it stores, cancels, or expires the run, and the run expiry job also deletes old events. A new call in the workflow run API, `GetProgress`, returns the events. For a run in progress, it also returns the progress, which the control plane builds from the expected materials and the events. The call has the access rules of the run view, and the run view does not change.

### Rollout

The automatic events and `describe` ship first, then the custom event command.

## Architecture and impact

**Behavior (containers)**

```mermaid
flowchart LR
  subgraph CLI["CLI (CI job)"]
    att["attestation init, add, push"]:::changed
    rec["run event recorder"]:::new
    evt["attestation event (M2)"]:::new
    desc["workflow run describe"]:::changed
  end
  subgraph CP["Control plane"]
    svcA["attestation API: RecordEvent"]:::new
    svcR["workflow run API: GetProgress"]:::new
    biz["run events use case"]:::new
    fin["store, cancel, expire"]:::changed
    exp["run expiry job"]:::changed
  end
  db[("workflow_run_events")]:::new
  att -->|action result| rec
  rec -->|event| svcA
  evt -->|custom event| svcA
  svcA -->|event| biz
  biz -->|event row| db
  fin -->|closing event row| db
  exp -->|old event rows, deleted| db
  db -->|event rows| biz
  biz -->|events and progress| svcR
  svcR -->|events and progress| desc
  classDef new fill:#d4f7d4,stroke:#2e7d32
  classDef changed fill:#fff4c2,stroke:#b8860b
```

Green: new. Yellow: changed. No color: unchanged.

Where does an event go from the CI job to the user? The CLI sends it to the attestation API. The control plane stores it with the run. `describe` gets it, and the progress that the control plane builds from it, through `GetProgress`.

**Data model**

```mermaid
erDiagram
  workflow_runs ||--o{ workflow_run_events : "has"
  workflow_run_events {
    uuid id "new"
    uuid workflow_run_id "new"
    timestamp created_at "new"
    string source "new"
    string type "new"
    string key "new"
    string status "new"
    string message "new"
    json attributes "new"
  }
```

One new table. A deleted run deletes its events. An index on the run and the time serves the reads, and an index on the time serves the deletion of old events.

| Impact on | What changes | Where |
|-----------|--------------|-------|
| Users | CI users see progress in `describe` (see User-facing changes). Operators get one new retention value. | `app/cli/cmd/`, `deployment/chainloop/` |
| Other parts of the product | The platform UI can poll `GetProgress` for the events and the progress. No change to it in this plan. The run store, cancel, and expiry paths write one more row, and the expiry job also deletes old events. | `app/controlplane/pkg/data/`, `app/controlplane/pkg/biz/` |
| Data and migrations | New table `workflow_run_events`, with a foreign key to `workflow_runs` (cascade delete). The same migration creates its two indexes. The table is new and empty, so the migration locks no existing rows. | `app/controlplane/pkg/data/ent/schema/`, `app/controlplane/pkg/data/ent/migrate/migrations/` |
| Rollout | Deploy the control plane before the CLI release. A CLI that comes first gets "not supported" and stops sending for the rest of each command. | none outside this repository |
| Compatibility | An older CLI sends no events, and `describe` shows its runs as today. Some older CLIs send events but no expected materials. Their runs get a progress from the materials of the contract, with no policy group materials. A new CLI against an older control plane stops sending for the rest of each command, with no warning. `describe` against an older control plane shows the run as today. | `app/cli/pkg/action/` |
| Rollback | Roll back the control plane. The table stays, unused, and no job deletes from it. The CLI gets "not supported" and shows no warning. | `app/controlplane/` |

## User-facing changes

### API

R-005, R-008, R-011 (M1) and R-009 (M2). `app/controlplane/api/controlplane/v1/workflow_run.proto`:

```diff
 service AttestationService {
   rpc Cancel(AttestationServiceCancelRequest) returns (AttestationServiceCancelResponse);
+  // Record a progress event on a run that is in progress. Informational only.
+  rpc RecordEvent(AttestationServiceRecordEventRequest) returns (AttestationServiceRecordEventResponse);
 }

 service WorkflowRunService {
   rpc View(WorkflowRunServiceViewRequest) returns (WorkflowRunServiceViewResponse);
+  // Progress and timeline of a run. Clients poll it while the run is in progress.
+  rpc GetProgress(WorkflowRunServiceGetProgressRequest) returns (WorkflowRunServiceGetProgressResponse);
 }
+
+message AttestationServiceRecordEventRequest {
+  string workflow_run_id = 1 [(buf.validate.field).string.uuid = true];
+  // id, created_at, and source are set by the server and ignored here.
+  WorkflowRunEvent event = 2 [(buf.validate.field).required = true];
+}
+message AttestationServiceRecordEventResponse {}
+
+message WorkflowRunServiceGetProgressRequest {
+  string workflow_run_id = 1 [(buf.validate.field).string.uuid = true];
+}
+message WorkflowRunServiceGetProgressResponse {
+  // Progress of a run in progress, built by the control plane. Not set for a finished run.
+  WorkflowRunProgress progress = 1;
+  // Timeline of the run, oldest first
+  repeated WorkflowRunEvent events = 2;
+}
+
+// One row for each expected material, then the materials not in the contract (spec D-012)
+message WorkflowRunProgress {
+  repeated Material materials = 1;
+  int32 required_total = 2;     // a group of materials counts once
+  int32 required_provided = 3;
+  WorkflowRunEvent.PolicyCounts attestation_policies = 4;
+  message Material { string name = 1; string material_type = 2; Requirement requirement = 3; string group = 4; Status status = 5; string value = 6; WorkflowRunEvent.PolicyCounts policies = 7; string last_error = 8; int32 failed_attempts = 9; }
+  enum Requirement { REQUIREMENT_UNSPECIFIED = 0; REQUIREMENT_REQUIRED = 1; REQUIREMENT_OPTIONAL = 2; REQUIREMENT_ONE_OF_GROUP = 3; REQUIREMENT_NOT_IN_CONTRACT = 4; }
+  enum Status { STATUS_UNSPECIFIED = 0; STATUS_MISSING = 1; STATUS_PROVIDED = 2; STATUS_FAILED = 3; }
+}
+
+message WorkflowRunEvent {
+  string id = 1;
+  google.protobuf.Timestamp created_at = 2;
+  Source source = 3;
+  Type type = 4 [(buf.validate.field).enum = {not_in: [0], defined_only: true}];
+  string key = 5 [(buf.validate.field).string = {min_len: 1, max_len: 128}];
+  Status status = 6 [(buf.validate.field).enum = {not_in: [0], defined_only: true}];
+  string message = 7 [(buf.validate.field).string.max_bytes = 1024];
+  oneof attributes { AttestationAttributes attestation = 10; MaterialAttributes material = 11; }
+  reserved 12; reserved "push"; // the push event was dropped (spec D-011)
+
+  enum Source { SOURCE_UNSPECIFIED = 0; SOURCE_CLI = 1; SOURCE_CONTROL_PLANE = 2; }
+  enum Type { TYPE_UNSPECIFIED = 0; TYPE_ATTESTATION = 1; TYPE_MATERIAL = 2; reserved 3; reserved "TYPE_PUSH"; } // TYPE_CUSTOM = 4 in M2
+  enum Status { STATUS_UNSPECIFIED = 0; STATUS_STARTED = 1; STATUS_SUCCEEDED = 2; STATUS_FAILED = 3; STATUS_CANCELED = 4; }
+  // Every string attribute below has [(buf.validate.field).string.max_len = 256] (D-010).
+  // Every policy name list has [(buf.validate.field).repeated = {max_items: 100, items: {string: {max_len: 256}}}].
+  message AttestationAttributes { string contract_name = 1; int32 contract_revision = 2; string runner_type = 3; bool remote_state = 4; string cli_version = 5; string attestation_digest = 6; PolicyCounts policies = 7; repeated ExpectedMaterial expected_materials = 8; }
+  // materials that init resolves, from the contract and its policy groups. Up to 1,000.
+  message ExpectedMaterial { string name = 1; string material_type = 2; bool optional = 3; string group = 4; }
+  message MaterialAttributes { string name = 1; string material_type = 2; string value = 3; string digest = 4; bool in_contract = 5; bool added_by_collector = 6; PolicyCounts policies = 7; }
+  message PolicyCounts { int32 evaluated = 1; int32 passed = 2; int32 violated = 3; int32 skipped = 4; repeated string violated_policies = 5; }
+}
```

### CLI

R-004. `chainloop workflow run describe` on a run in progress, before:

```console
$ chainloop workflow run describe --id 7c1e...
│ State          │ initialized │
INF the attestation crafting process is in progress, it has not been received yet
```

After. JSON output (`-o json`) gets an `events` list with the fields of the API message. It also gets the `progress` object of `GetProgress`. For each material, it has the requirement, status, value, policy counts, last error, and failed attempts. It also has the required counts and the attestation policy counts.

```console
$ chainloop workflow run describe --id 7c1e...
│ State          │ initialized         │
Timeline (reported progress) · started 10:00:02 · running for 5m43s · 1 of 2 required provided · attestation policies: 2 passed
├─ 10:00:02  ✓ initialized                   contract build rev 3 · GITHUB_ACTION · local state · policies: 2 passed
├─ 10:02:21  ✓ added evidence `sast-report`  optional · policies: 1 passed, 1 violated
├─ 10:03:10  ✓ added evidence `sbom`         required · policies: 2 passed · 1 failed attempt
│  ├─ 10:03:10  ✗ invalid CycloneDX document: missing bomFormat
│  └─ 10:04:05  ✓ succeeded
├─ 10:05:30  ✓ added evidence `build-log`    not in contract
├─           ○ missing evidence `image`      required
└─           ● waiting for push
```

After the push, the timeline shows as history after the signed attestation. Its last line comes from the closing event:

```console
└─ 10:08:23  ✓ pushed and stored  policies: 3 passed · sha256:4de7a1b2c3d4…
```

R-009 (M2). New command:

```console
$ chainloop attestation event sast-scan --status started --message "Semgrep, ruleset p/ci"
INF event recorded
```

### Deployment

R-007. `deployment/chainloop/values.yaml`, rendered into the control plane config map. No operator action on upgrade:

```yaml
  ## @param controlplane.attestations.workflowRunEventsRetention Age after which workflow run events are deleted. Use seconds with an "s" suffix, for example "7776000s"
  attestations:
    workflowRunExpirationWindow: "3600s"
    workflowRunExpirationCheckInterval: "60s"
    workflowRunEventsRetention: "7776000s"   # new, 90 days
```

## Milestones

| # | Milestone | You get | Requirements | Depends on |
|---|-----------|---------|--------------|------------|
| M1 | Automatic progress | `describe` shows a run in progress: elapsed time, provided and missing materials, policy counts, and the timeline | R-002, R-004 to R-008, R-010, R-011 (R-010 and R-011 supersede R-001 and R-003) | none |
| M2 | Custom events | A pipeline adds its own steps to the timeline with `chainloop attestation event` | R-009 | M1 |

### M1: Automatic progress

The control plane gets the event table, the write call, the closing events, and the deletion of old events. `GetProgress` returns the events and the progress. The CLI records events from `init` and `add`, the store closes the timeline, and `describe` shows them. The write call copies `Store`, the run view returns the events and the progress, and the run expiry job also deletes old events.

**Done when:** a CI attestation with a failed and a repeated `add` shows in `describe` as in User-facing changes. The closing event matches the run status after store, reset, and expiry. Tested by the CLI action tests and the control plane integration tests.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 07 · Add the event calls and messages to the API, with the access rules of the run (R-005, R-008, R-011)</strong></summary>

Add the calls and messages of the API snippet, without the custom type, and with the bounds of each field (spec D-010). Classify each call as shown, so each role and API token has the same access to events as to the run. No new policy is added, so no token policy migration is needed.

| New call | Classified as | Copies |
|----------|---------------|--------|
| `RecordEvent` | exempt from the authz middleware. The existing `AttestationService` rules apply the attestation auth, with no change to the gRPC server. | the classification of `Store` and `Cancel` |
| `GetProgress` | operations map entry with `PolicyWorkflowRunRead` | `View` |

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/workflow_run.proto` | Add the calls and messages. Run `buf format -w` and `make api`. |
| `app/controlplane/api/gen/` | Generated code. Keep `frontend/google/protobuf/descriptor.ts` as on main. |
| `app/controlplane/pkg/authz/authz.go` | Map `/controlplane.v1.WorkflowRunService/GetProgress` to `PolicyWorkflowRunRead`. |
| `app/controlplane/pkg/authz/authz_consistency_test.go` | Add `RecordEvent` to the exempt list next to `Store` and `Cancel`. |

</details>

<details>
<summary><strong>02 / 07 · Store events with the run, only while the run is in progress (R-006, R-008)</strong></summary>

Add the `WorkflowRunEvent` Ent schema with an edge to the run and cascade delete. Follow the repository rule for indexes: `CREATE INDEX CONCURRENTLY` and `atlas:txmode none`. Add a use case with `Record(ctx, runID, event) (*WorkflowRunEvent, error)`, `List(ctx, runID)`, and `DeleteOlderThan(ctx, t, limit)`. `Record` locks the run row in a transaction. It rejects a run that is not initialized or that has 1,000 events, then inserts. Both rejections return a new biz `ErrFailedPrecondition`. Add it to the shared error handler of the service layer, so that it maps to the gRPC code `FailedPrecondition`. So no event lands after the closing event. `List` returns the events of the run, oldest first. Run `make generate`, `make migration_sync`, and `wire ./...`.

| File | Change |
|------|--------|
| `app/controlplane/pkg/data/ent/schema/workflowrunevent.go` | New schema, indexes on (run, created_at) and (created_at). |
| `app/controlplane/pkg/data/ent/schema/workflowrun.go` | Add the edge to the events. |
| `app/controlplane/pkg/data/workflowrunevent.go` | New repository. |
| `app/controlplane/pkg/biz/workflowrunevent.go` | New use case and repository interface. |
| `app/controlplane/pkg/biz/errors.go` | Add `ErrFailedPrecondition` and `IsErrFailedPrecondition`. |
| `app/controlplane/internal/service/service.go` | Map `IsErrFailedPrecondition` to `codes.FailedPrecondition` in the shared error handler. |
| `app/controlplane/pkg/biz/biz.go`, `app/controlplane/pkg/data/data.go`, `app/controlplane/cmd/wire_gen.go` | Add the providers, run `wire ./...`. |
| `app/controlplane/pkg/data/workflowrunevent_integration_test.go` | Add tests: finished run rejected, limit reached, order, the events of another run never show, cascade delete. |

</details>

<details>
<summary><strong>03 / 07 · Close the timeline when the run is stored, canceled, or expired (R-006)</strong></summary>

Wrap the status update and the insert of the closing `chainloop.attestation` event in one transaction, with source CONTROL_PLANE. `Expire` locks the run row and skips the update and the insert when the run is no longer initialized. So a run that a store finishes during the sweep gets one closing event. On store, read the attestation digest from the run row, because the store path saves it before it finishes the run. Do not change the signature.

| Run change | Closing status | Code |
|------------|----------------|------|
| Store | succeeded, with the digest | `MarkAsFinished` |
| Reset, trigger CANCELLATION | canceled | `MarkAsFinished` |
| Reset, trigger FAILURE | failed | `MarkAsFinished` |
| Expiry | failed, message "expired" | `Expire` |

| File | Change |
|------|--------|
| `app/controlplane/pkg/data/workflowrun.go` | Use a transaction in `MarkAsFinished` and `Expire`, and insert the event. |
| `app/controlplane/pkg/data/workflowrunevent_integration_test.go` | Add a table test for the four rows, and a test that expiry skips a stored run. |
| `app/controlplane/pkg/biz/attestationstate_integration_test.go` | Change the existing test that expires a finished run to use a run in progress, because expiry now skips a finished run. |

</details>

<details>
<summary><strong>04 / 07 · Serve the write call with the checks of Store, and GetProgress with the checks of View (R-011)</strong></summary>

`RecordEvent` copies the checks of `Store` in the same order. Then it sets the source to CLI. It accepts the types ATTESTATION and MATERIAL, with a key that starts with `chainloop.`, and an attributes field that matches the type. `GetProgress` copies the checks of `View`. It returns the events of the run, and, for a run in progress, the progress that `BuildWorkflowRunProgress` builds. The expected materials come from the start event, or else from the contract version. `View` does not change.

| Caller | `RecordEvent` | `GetProgress` |
|--------|---------------|--------|
| Any caller that `Store` accepts for the run | allowed | allowed |
| Token pinned to another workflow | denied | allowed, as `View` allows the project of the token |
| API token scoped to another project | denied | denied |
| User who can only view the project | denied | allowed |
| User with no access to the project | denied | denied |
| Any caller, run in another organization | not found | not found |

| File | Change |
|------|--------|
| `app/controlplane/internal/service/attestation.go` | Add `RecordEvent`. |
| `app/controlplane/internal/service/workflowrun.go` | Add `GetProgress`. |
| `app/controlplane/pkg/biz/workflowrunprogress.go` | `BuildWorkflowRunProgress`: one row for each expected material, the last successful add for the provided state, failed attempts, groups counted once. |
| `app/controlplane/internal/service/workflowrunevent_integration_test.go` | Add an integration table test for each row, and for a type that does not match its attributes. For each row, check that `RecordEvent` gives the same result as `Store`, and `GetProgress` the same result as `View`. Check that `GetProgress` returns the events and the progress of a run in progress. |

</details>

<details>
<summary><strong>05 / 07 · Delete events after the retention period, in the run expiry job (R-007)</strong></summary>

Add a retention duration to the attestations section of the config, with a default of 90 days. Give the expirer the run events use case of step 02. In the existing expiry loop, after it expires runs, call `DeleteOlderThan` in batches. Add the Helm value, add its row to the chart README by hand, and bump the chart patch version.

| File | Change |
|------|--------|
| `app/controlplane/internal/conf/controlplane/config/v1/conf.proto` | Add `workflow_run_events_retention`. |
| `app/controlplane/pkg/biz/workflowrun.go` | Add the use case to the expirer constructor, and delete old events in the sweep. |
| `app/controlplane/pkg/data/workflowrunevent.go` | Add the batched delete. |
| `app/controlplane/cmd/main.go`, `wire_gen.go`, `main_test.go` | Pass the retention to the expirer options, run `wire ./...`, add the field to the options mapping test. |
| `deployment/chainloop/values.yaml`, `README.md`, `templates/controlplane/configmap.yaml`, `Chart.yaml` | Add the value and its `@param` line, add the README row by hand (the repository has no README generator), render the value, bump the patch version. |
| `app/controlplane/pkg/biz/mocks/WorkflowRunEventRepo.go`, `.mockery.yml` | Add the repository interface to mockery, and generate the mock. |
| `app/controlplane/pkg/biz/workflowrun_test.go` | Add a test: only events older than the period go. |
| `app/controlplane/pkg/biz/workflowrun_options_test.go` | Add a test of the retention default. |

</details>

<details>
<summary><strong>06 / 07 · Record events from init and add, so the run shows its progress (R-010, R-002, R-005)</strong></summary>

Add a recorder to the CLI actions: `Record(ctx, event) error` sends with a 2-second timeout. It cuts the message to 1 KB, the value to 256 characters, and each list of policy names to 100 names. The callers in M1 do not stop on its error. At the end of `init`, after the collectors and the init policies, `init` records the start with the init policy counts and the expected materials. These are the materials of the contract and its policy groups, as `init` resolves them, up to 1,000. Then it records the materials that collectors added. `add` records success or the error. An `add` that expands an archive into more than 20 materials records one summary event, as the spec describes. A smaller archive records one event for each material. Both also record an event for the evidence material of the archive file (`<prefix>-archive`). `push` records no event: the closing event of the store shows it (spec D-011). The policy counts come from the evaluations in the crafting state.

| Answer of the control plane | Recorder |
|-----------------------------|----------|
| `Unimplemented` | turns off for the rest of the command. M1 callers show no warning. `Record` still returns the error, so the M2 command can warn. |
| `InvalidArgument`, `FailedPrecondition` | warning |
| timeout or network error | debug log |

| File | Change |
|------|--------|
| `app/cli/pkg/action/runevents.go` | New recorder and the builders for each event type. |
| `app/cli/pkg/action/attestation_init.go`, `attestation_add.go` | Record after each action of `init` and `add`. |
| `app/cli/pkg/action/runevents_test.go` | Add table tests: limits cut, each answer row, a failed send keeps the result, no env vars or annotations in the event. Test an archive above and at 20 materials, each with the event of the archive file. Test that the start event lists the expected materials. |

</details>

<details>
<summary><strong>07 / 07 · Show the progress in workflow run describe (R-004, R-011)</strong></summary>

`describe` calls `GetProgress` after `View`, and shows the events and the progress that it returns, with no logic of its own for the checklist (spec D-012). It shows the timeline as a tree: one line for each step, with the events of a repeated step below it. A step shows its last successful add, with the failed attempts below it, as the progress does. The materials that the progress lists as missing show as "missing evidence" lines. The last line is "pushed and stored" from the closing event (spec D-011). It shows the policy status of the signed attestation and the short digest. A run in progress ends with "waiting for push", and a reset or expired run ends with its status and message. For a finished run, it prints the timeline after the attestation. A run with no events from the CLI, as from an older CLI, shows no timeline. Any error from `GetProgress` keeps the current output, and `describe` does not fail. `Unimplemented` gives a debug log, and other errors give a warning.

| File | Change |
|------|--------|
| `app/cli/pkg/action/workflow_run_describe.go` | Call `GetProgress`, and map its events and progress. |
| `app/cli/cmd/workflow_workflow_run_describe.go` | Print the timeline after the run table, and after the attestation for a finished run. |
| `app/cli/cmd/workflow_run_timeline.go` | Render the timeline tree from the events and the progress. |
| `app/cli/cmd/workflow_run_timeline_test.go` | Add tests of the exact output: run in progress, a failed add after a successful one, stored run, blocked run, expired run. |
| `app/cli/pkg/action/workflow_run_describe_test.go` | Add table tests: a run in progress with its progress, an expired run, a run with no events, `Unimplemented`, other error. |
| `app/cli/pkg/action/runevents_compat_test.go` | Add a test with an in-process gRPC server that has the services but not the new calls, as an older control plane. `Record` and `GetProgress` return `Unimplemented`, and the `add` and `describe` callers succeed. |

</details>

Verify: `make -C app/controlplane test && make -C app/cli test && make -C app/controlplane lint && make -C app/cli lint`

### M2: Custom events

The control plane accepts the custom type, and the CLI gets `chainloop attestation event`. The command finds the run in the same way as `attestation status`, and uses the recorder of M1.

**Done when:** `chainloop attestation event` between `init` and `push` shows its step in `describe`. A key that is not in the annotation name format is rejected, and a failure exits with success. Tested by the service and CLI tests.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 01 · Add chainloop attestation event, so a pipeline records its own steps (R-009)</strong></summary>

Add `TYPE_CUSTOM`. `RecordEvent` accepts it with no attributes, and a key in the annotation name format (`^[\w-]+$`), up to 64 characters. Add the command with `--status` (started, succeeded, failed, canceled) and `--message`. It loads the run from the attestation state, local or with `--attestation-id`, and calls the recorder. On an error it prints a warning and exits with success. Regenerate the CLI docs with `make generate`.

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/workflow_run.proto` | Add `TYPE_CUSTOM`. Run `buf format -w` and `make api`. |
| `app/controlplane/internal/service/attestation.go` | Check the key format for each type. |
| `app/controlplane/internal/service/attestation_test.go` | Add table tests: key with a dot, key over 64 characters, custom type with attributes. |
| `app/cli/cmd/attestation_event.go`, `app/cli/pkg/action/attestation_event.go` | New command and action. |
| `app/cli/pkg/action/attestation_event_test.go` | Add tests: no attestation in progress, a failure exits with success. |
| `app/cli/documentation/` | Generated docs. |

</details>

Verify: `make -C app/controlplane test && make -C app/cli test`

## Open Questions

None.

## Skipped and risks

| Skipped step | Reason | Follow-up |
|--------------|--------|-----------|
| The run page in the UI | The UI is in another repository (spec Non-Goal). | A ticket in the platform repository |
| Expiry on inactivity, events on the audit bus | Spec Non-Goals. | none |

Not checked: the load of 1,000 events for each run on the largest installs. Also not checked: whether `GetProgress`, with up to 1,000 events and the progress, can serve the poll rate of the platform UI.

| Risk | Mitigation |
|------|------------|
| The run row lock in `Record` adds wait on a busy run. | One short transaction for each event, and at most 1,000 events for each run. |
| One more call on each `add` slows the CI job. | The 2-second timeout, and the recorder turns off after "not supported". |
| `describe` shows a material as missing after a lost event. | It labels the data as reported progress (spec D-003). |
