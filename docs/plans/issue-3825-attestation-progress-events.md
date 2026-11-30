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

`chainloop workflow run describe` on a run in progress shows the elapsed time and each contract material as provided or missing. It also shows the policy counts so far and a timeline of steps. A pipeline can add its own steps with `chainloop attestation event`. After the push, the same command shows the signed attestation, with the timeline as history.

### How

The CLI records a run event after each attestation action, through a new call in the attestation API. The call is best effort, as other optional CLI calls are. The control plane stores the events in a new table next to the workflow run. It closes the timeline when it stores, cancels, or expires the run, and the run expiry job also deletes old events. A new call in the workflow run API returns the events, with the same project access rules as the run view.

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
    svcR["workflow run API: ListEvents"]:::new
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
  biz -->|events| svcR
  svcR -->|events| desc
  classDef new fill:#d4f7d4,stroke:#2e7d32
  classDef changed fill:#fff4c2,stroke:#b8860b
```

Green: new. Yellow: changed. No color: unchanged.

Where does an event go from the CI job to the user? The CLI sends it to the attestation API. The control plane stores it with the run, and `describe` gets it through the run API.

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
| Other parts of the product | The platform UI can poll the new read call. No change to it in this plan. The run store, cancel, and expiry paths write one more row, and the expiry job also deletes old events. | `app/controlplane/pkg/data/`, `app/controlplane/pkg/biz/` |
| Data and migrations | New table `workflow_run_events`, with a foreign key to `workflow_runs` (cascade delete). The same migration creates its two indexes. The table is new and empty, so the migration locks no existing rows. | `app/controlplane/pkg/data/ent/schema/`, `app/controlplane/pkg/data/ent/migrate/migrations/` |
| Rollout | Deploy the control plane before the CLI release. A CLI that comes first gets "not supported" and stops sending for the rest of each command. | none outside this repository |
| Compatibility | An older CLI sends no events, and `describe` shows its runs as today. A new CLI against an older control plane stops sending for the rest of each command, with no warning. `describe` against an older control plane shows the run as today. | `app/cli/pkg/action/` |
| Rollback | Roll back the control plane. The table stays, unused, and no job deletes from it. The CLI gets "not supported" and shows no warning. | `app/controlplane/` |

## User-facing changes

### API

R-003, R-005, R-008 (M1) and R-009 (M2). `app/controlplane/api/controlplane/v1/workflow_run.proto`:

```diff
 service AttestationService {
   rpc Cancel(AttestationServiceCancelRequest) returns (AttestationServiceCancelResponse);
+  // Record a progress event on a run that is in progress. Informational only.
+  rpc RecordEvent(AttestationServiceRecordEventRequest) returns (AttestationServiceRecordEventResponse);
 }

 service WorkflowRunService {
   rpc View(WorkflowRunServiceViewRequest) returns (WorkflowRunServiceViewResponse);
+  // Events of a run, oldest first. Optional after_event_id returns only newer events.
+  rpc ListEvents(WorkflowRunServiceListEventsRequest) returns (WorkflowRunServiceListEventsResponse);
 }
+
+message AttestationServiceRecordEventRequest {
+  string workflow_run_id = 1 [(buf.validate.field).string.uuid = true];
+  // id, created_at, and source are set by the server and ignored here.
+  WorkflowRunEvent event = 2 [(buf.validate.field).required = true];
+}
+message AttestationServiceRecordEventResponse {}
+
+message WorkflowRunServiceListEventsRequest {
+  string workflow_run_id = 1 [(buf.validate.field).string.uuid = true];
+  string after_event_id = 2 [(buf.validate.field) = {ignore: IGNORE_IF_ZERO_VALUE, string: {uuid: true}}];
+}
+message WorkflowRunServiceListEventsResponse {
+  repeated WorkflowRunEvent events = 1;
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
+  message AttestationAttributes { string contract_name = 1; int32 contract_revision = 2; string runner_type = 3; bool remote_state = 4; string cli_version = 5; string attestation_digest = 6; PolicyCounts policies = 7; repeated string blocking_policies = 8; }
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

After. JSON output (`-o json`) gets an `events` list with the fields of the API message. It also gets a `progress` object with the materials, the required counts, the attestation policy counts, and the steps.

```console
$ chainloop workflow run describe --id 7c1e...
│ State          │ in progress         │
│ Running for    │ 5m45s               │
Materials (reported progress)                     1 of 2 required provided
  sbom         SBOM_CYCLONEDX_JSON  required  provided  2 passed   (1 failed add)
  image        CONTAINER_IMAGE      required  missing
  sast-report  SARIF                optional  provided  1 passed, 1 violated
  build-log    ARTIFACT             not in contract
Policies (reported progress)   attestation: 2 passed
Timeline
  10:00:02  attestation   started    5m43s
  10:02:21  sast-report   succeeded
  10:03:10  sbom          failed     55s    invalid CycloneDX document: missing bomFormat
  10:04:05  sbom          succeeded
  10:05:30  build-log     succeeded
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
| M1 | Automatic progress | `describe` shows a run in progress: elapsed time, provided and missing materials, policy counts, and the timeline | R-001 to R-008, R-010, R-011 | none |
| M2 | Custom events | A pipeline adds its own steps to the timeline with `chainloop attestation event` | R-009 | M1 |

### M1: Automatic progress

The control plane gets the event table, the write and read calls, the closing events, and the deletion of old events. The CLI records events from `init` and `add`, the store closes the timeline, and `describe` shows them. The write call copies `Store`, the read call copies the run view, and the run expiry job also deletes old events.

**Done when:** a CI attestation with a failed and a repeated `add` shows in `describe` as in User-facing changes. The closing event matches the run status after store, reset, and expiry. Tested by the CLI action tests and the control plane integration tests.

**Steps**, in build order. Open a step to see what changes and the files it touches.

<details>
<summary><strong>01 / 07 · Add the event calls and messages to the API, with the access rules of the run (R-003, R-005, R-008)</strong></summary>

Add the calls and messages of the API snippet, without the custom type, and with the bounds of each field (spec D-010). Classify each call as shown, so each role and API token has the same access to events as to the run. No new policy is added, so no token policy migration is needed.

| New call | Classified as | Copies |
|----------|---------------|--------|
| `RecordEvent` | exempt from the authz middleware. The existing `AttestationService` rules apply the attestation auth, with no change to the gRPC server. | the classification of `Store` and `Cancel` |
| `ListEvents` | operations map entry with `PolicyWorkflowRunRead` | `View` |

| File | Change |
|------|--------|
| `app/controlplane/api/controlplane/v1/workflow_run.proto` | Add the calls and messages. Run `buf format -w` and `make api`. |
| `app/controlplane/api/gen/` | Generated code. Keep `frontend/google/protobuf/descriptor.ts` as on main. |
| `app/controlplane/pkg/authz/authz.go` | Map `/controlplane.v1.WorkflowRunService/ListEvents` to `PolicyWorkflowRunRead`. |
| `app/controlplane/pkg/authz/authz_consistency_test.go` | Add `RecordEvent` to the exempt list next to `Store` and `Cancel`. |

</details>

<details>
<summary><strong>02 / 07 · Store events with the run, only while the run is in progress (R-006, R-008)</strong></summary>

Add the `WorkflowRunEvent` Ent schema with an edge to the run and cascade delete. Follow the repository rule for indexes: `CREATE INDEX CONCURRENTLY` and `atlas:txmode none`. Add a use case with `Record(ctx, runID, event) (*WorkflowRunEvent, error)`, `List(ctx, runID, afterID)`, and `DeleteOlderThan(ctx, t, limit)`. `Record` locks the run row in a transaction. It rejects a run that is not initialized or that has 1,000 events, then inserts. Both rejections return a new biz `ErrFailedPrecondition`. Add it to the shared error handler of the service layer, so that it maps to the gRPC code `FailedPrecondition`. So no event lands after the closing event. `List` finds the `afterID` event only inside the same run, and returns the oldest first. Run `make generate`, `make migration_sync`, and `wire ./...`.

| File | Change |
|------|--------|
| `app/controlplane/pkg/data/ent/schema/workflowrunevent.go` | New schema, indexes on (run, created_at) and (created_at). |
| `app/controlplane/pkg/data/ent/schema/workflowrun.go` | Add the edge to the events. |
| `app/controlplane/pkg/data/workflowrunevent.go` | New repository. |
| `app/controlplane/pkg/biz/workflowrunevent.go` | New use case and repository interface. |
| `app/controlplane/pkg/biz/errors.go` | Add `ErrFailedPrecondition` and `IsErrFailedPrecondition`. |
| `app/controlplane/internal/service/service.go` | Map `IsErrFailedPrecondition` to `codes.FailedPrecondition` in the shared error handler. |
| `app/controlplane/pkg/biz/biz.go`, `app/controlplane/pkg/data/data.go`, `app/controlplane/cmd/wire_gen.go` | Add the providers, run `wire ./...`. |
| `app/controlplane/pkg/data/workflowrunevent_integration_test.go` | Add tests: finished run rejected, limit reached, order, `afterID` of another run returns nothing, cascade delete. |

</details>

<details>
<summary><strong>03 / 07 · Close the timeline when the run is stored, canceled, or expired (R-011)</strong></summary>

Wrap the status update and the insert of the closing `chainloop.attestation` event in one transaction, with source CONTROL_PLANE. `Expire` locks the run row and skips the update and the insert when the run is no longer initialized. So a run that a store finishes during the sweep gets one closing event. On store, read the attestation digest from the run row, because the store path saves it before it finishes the run. The store path also reads the predicate of the attestation that it stores. It passes the attestation policy counts and the gated policies with violations to `MarkAsFinished` (spec R-011). The use case takes them as an option, and the repository as a new parameter. The list of gated policies is empty when the predicate shows a bypass of the check. When the policy evaluations are in the CAS and not in the predicate, the closing event has no policy results.

| Run change | Closing status | Code |
|------------|----------------|------|
| Store | succeeded, with the digest, the attestation policy counts, and the gated policies | `MarkAsFinished` |
| Reset, trigger CANCELLATION | canceled | `MarkAsFinished` |
| Reset, trigger FAILURE | failed | `MarkAsFinished` |
| Expiry | failed, message "expired" | `Expire` |

| File | Change |
|------|--------|
| `app/controlplane/pkg/data/workflowrun.go` | Use a transaction in `MarkAsFinished` and `Expire`, and insert the event. |
| `app/controlplane/pkg/biz/workflowrunevent.go`, `app/controlplane/internal/service/attestation.go` | Read the policy results from the stored predicate, and pass them to `MarkAsFinished`. |
| `app/controlplane/pkg/data/workflowrunevent_integration_test.go` | Add a table test for the four rows, and a test that expiry skips a stored run. |
| `app/controlplane/pkg/biz/attestationstate_integration_test.go` | Change the existing test that expires a finished run to use a run in progress, because expiry now skips a finished run. |

</details>

<details>
<summary><strong>04 / 07 · Serve the write and read calls with the checks of Store and View (R-003)</strong></summary>

`RecordEvent` copies the checks of `Store` in the same order. Then it sets the source to CLI. It accepts the types ATTESTATION and MATERIAL, with a key that starts with `chainloop.`, and an attributes field that matches the type. `ListEvents` copies the checks of `View`.

| Caller | `RecordEvent` | `ListEvents` |
|--------|---------------|--------------|
| Any caller that `Store` accepts for the run | allowed | allowed |
| Token pinned to another workflow | denied | as for `View` |
| API token scoped to another project | denied | denied |
| User who can only view the project | denied | allowed |
| User with no access to the project | denied | denied |
| Any caller, run in another organization | not found | not found |

| File | Change |
|------|--------|
| `app/controlplane/internal/service/attestation.go` | Add `RecordEvent`. |
| `app/controlplane/internal/service/workflowrun.go` | Add `ListEvents`. |
| `app/controlplane/internal/service/workflowrunevent_integration_test.go` | Add an integration table test for each row, and for a type that does not match its attributes. For each row, check that `RecordEvent` gives the same result as `Store`, and `ListEvents` the same result as `View`. |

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

Add a recorder to the CLI actions: `Record(ctx, event) error` sends with a 2-second timeout. It cuts the message to 1 KB, the value to 256 characters, and each list of policy names to 100 names. The callers in M1 do not stop on its error. At the end of `init`, after the collectors and the init policies, `init` records the start with the init policy counts. Then it records the materials that collectors added. `add` records success or the error. An `add` that expands an archive into more than 20 materials records one summary event, as the spec describes. A smaller archive records one event for each material. Both also record an event for the evidence material of the archive file (`<prefix>-archive`). `push` records no event: the closing event of the store shows it (spec D-011). Move the gate check from the push command into the push action, as a function that returns the blocking policies. The policy counts come from the evaluations in the crafting state.

| Answer of the control plane | Recorder |
|-----------------------------|----------|
| `Unimplemented` | turns off for the rest of the command. M1 callers show no warning. `Record` still returns the error, so the M2 command can warn. |
| `InvalidArgument`, `FailedPrecondition` | warning |
| timeout or network error | debug log |

| File | Change |
|------|--------|
| `app/cli/pkg/action/runevents.go` | New recorder and the builders for each event type. |
| `app/cli/pkg/action/attestation_init.go`, `attestation_add.go`, `attestation_push.go` | Record after each action of `init` and `add`. Add the gate function to `attestation_push.go`. |
| `app/cli/cmd/attestation_push.go` | Call the gate function of the action in `validatePolicyEnforcement`. |
| `app/cli/pkg/action/runevents_test.go` | Add table tests: limits cut, each answer row, a failed send keeps the result, no env vars or annotations in the event. Also test the gate function. Test an archive above and at 20 materials, each with the event of the archive file. |

</details>

<details>
<summary><strong>07 / 07 · Show the progress in workflow run describe (R-004)</strong></summary>

`describe` calls `ListEvents` for each run. When the run state is initialized, it joins the contract materials of the run view with the latest material event for each `MaterialAttributes.name`. It adds the other materials as not in the contract. It takes the attestation policy counts from the closing event of the store, or else from the start event. It shows the timeline as a tree: one line for each step, with the events of a repeated step below it. The last line is "pushed and stored" from the closing event, with the policy counts, the gated policies, and the short digest. A run in progress ends with "waiting for push", and a reset or expired run ends with its status and message. For a finished run, it prints the timeline after the attestation. Any error from `ListEvents` keeps the current output, and `describe` does not fail. `Unimplemented` gives a debug log, and other errors give a warning.

| File | Change |
|------|--------|
| `app/cli/pkg/action/workflow_run_describe.go` | Call `ListEvents`, build the checklist and the steps. |
| `app/cli/cmd/workflow_workflow_run_describe.go` | Print the materials, policies, and timeline. |
| `app/cli/pkg/action/workflow_run_describe_test.go` | Add table tests: failed then repeated add, material not in the contract, required material missing, expired run, `Unimplemented`, other error. |
| `app/cli/pkg/action/runevents_compat_test.go` | Add a test with an in-process gRPC server that has the services but not the new calls, as an older control plane. `Record` returns `Unimplemented`, and the `add` and `describe` callers succeed. |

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

Not checked: the load of 1,000 events for each run on the largest installs. Also not checked: whether the new call can serve the poll rate of the platform UI.

| Risk | Mitigation |
|------|------------|
| The run row lock in `Record` adds wait on a busy run. | One short transaction for each event, and at most 1,000 events for each run. |
| One more call on each `add` slows the CI job. | The 2-second timeout, and the recorder turns off after "not supported". |
| `describe` shows a material as missing after a lost event. | It labels the data as reported progress (spec D-003). |
