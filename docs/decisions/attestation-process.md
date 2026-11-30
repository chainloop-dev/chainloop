<!--
AGENT INSTRUCTIONS. Keep this comment. Read it before you change this file.

The br:eng-adr skill writes this page. Do not edit it by hand, and do not change it as part of other work. A person approves each change before the skill writes it, and the area owner reviews it in a PR.

Structure. The index (README.md) has the parts Areas (the area map), Relationships, Repository-wide decisions, Non-Confirmed, Superseded, and Open conflicts. An area page has the parts Language, Current decisions, Non-Confirmed, Superseded, and Open conflicts. Each decision is a "### <PFX>-NNN: <title>" entry with the choice, then the lines Why, Rejected, Deciders, Source, and Code.
- Current decisions and Repository-wide decisions: the rules that hold today. Follow them. The page holds only choices that a reader of the code would likely get wrong. It does not describe how the system works: for that, read the code or the specs.
- Non-Confirmed: decisions that the code does not show yet, for example a plan in a spec. They are not rules yet.
- Superseded: old decisions, struck through, each with the ID of the decision that replaced it. They are history only.
- Open conflicts: drift and disagreements that a person must settle.
- Language: the words of the area, and the words to avoid.

- Before you change the behavior of an area, read its current decisions and its Language. The page leaves out smaller decisions (the "Not shown" line), so also check the Decision Records of the specs that the page lists. Read the linked spec for the reasons.
- To record a decision that the team made and built: run br:eng-adr new.
- To change a decision, or to make one that is not built yet: write a spec with br:eng-spec. Its Decision Record entry says "replaces <PFX>-NNN".
- To refresh this page from the specs and the code: run br:eng-adr reconcile.
- Never renumber or reuse a decision ID. Never delete a decision: supersede it.
- When your code goes against a current decision, say so in your PR. Do not edit this page to match the code.
-->

# Attestation Process: Current Decisions

> Written by `eng-adr`. To change a decision, write a spec or run `eng-adr new`. Do not edit this page by hand.

**Purpose:** The attestation lifecycle of the CLI (`init`, `add`, `status`, `push`, `reset`, `verify`), and how it selects its organization and project. **Owner:** migmartri. **Does not own:** AI coding session evidence (Chainloop Trace), and login and tokens (Authentication). **Specs:** [issue-3063-attestation-repo-config](../specs/issue-3063-attestation-repo-config.md). **Last refresh:** 2026-11-30, commit 9887921b.

## Language

- **Repository config**: the nearest `.chainloop.yml` (or `.chainloop.yaml`), from the current directory up to the repository root. It pins `organization` and `projectName`. _Avoid_: "workflow file", because the attestation commands do not read a workflow from it.
- **Saved default**: the organization that the CLI keeps in its own configuration for the user. _Avoid_: "default org" without a qualifier, because the repository config can also give an organization.

## Current decisions

### ATT-001: Organization order is flag, environment variable, repository config, saved default
The `--org` flag and its environment variable win. For `init`, `add`, `push`, `status`, and `reset`, the repository config applies only when neither is set, and it comes before the saved default.
- Partly replaced by ATT-006: the place of the local attestation state, which comes before the repository config.
- Why: the file pins the organization for the repository.
- Rejected: the saved default before the file (most users have a saved default, so the file would almost never apply).
- Deciders: migmartri, javirln
- Source: [issue-3063-attestation-repo-config D-002](../specs/issue-3063-attestation-repo-config.md)
- Code: verified: `app/cli/cmd/attestation.go`, `app/cli/cmd/root.go`. For a command other than init, when the repository config gives no organization, the organization of the local attestation state comes before the saved default (`attestation.go`).

### ATT-002: init, add, push, status, and reset read the organization from the file
The attestation commands that contact the control plane read the organization from the repository config. They are `init`, `add`, `push`, `status`, and `reset`.
- Partly replaced by ATT-006: after `init`, `add`, `push`, `status`, and `reset` use the organization of the local attestation state before the organization of the file.
- Why: with remote state, a command must connect to the correct organization before it can load the state.
- Deciders: migmartri, javirln
- Source: [issue-3063-attestation-repo-config D-004](../specs/issue-3063-attestation-repo-config.md)
- Code: verified: the five commands that R-003 lists read the file (`app/cli/cmd/attestation.go`). `attestation verify` does not read it. It calls only the trusted root service, which needs no organization (`app/cli/pkg/action/attestation_verify.go`).

### ATT-003: One reader of `.chainloop.yml` for attestation and trace
Attestation commands and Trace read the repository config through one package.
- Why: two readers already disagreed on the file order.
- Rejected: a second change to the attestation reader only.
- Deciders: migmartri, javirln
- Source: [issue-3063-attestation-repo-config D-007](../specs/issue-3063-attestation-repo-config.md)
- Code: verified for reads: `app/cli/internal/repositoryconfig/config.go`, used by `app/cli/cmd/attestation.go` and `app/cli/internal/trace/config/config.go`. Writes still use their own lookup.

### ATT-004: The repository config organization acts as `--org`, with a check for API tokens
The organization from the file has the same effect as `--org` for the run. It is not saved as the default. When an API token belongs to a different organization, the command stops with an error that names both.
- Partly replaced by ATT-006: after `init`, the file does not act as `--org`. The organization of the local attestation state comes first.
- Why: one rule for users: the file is a `--org` that the repository keeps.
- Rejected: an exact copy of `--org` (with an API token, it ignores a different organization with no message). A warning only (CI logs often hide it).
- Deciders: migmartri, javirln
- Source: [issue-3063-attestation-repo-config D-010](../specs/issue-3063-attestation-repo-config.md)
- Code: verified: `app/cli/cmd/attestation.go`, `app/cli/internal/token/token.go`, `app/cli/cmd/root.go`.

### ATT-005: A non-JSON ARTIFACT evaluates as an empty object
When the content of an `ARTIFACT` material is not JSON, for example a ZIP file, the policies get an empty object plus `chainloop_metadata`. The material does not fail. A JSON `ARTIFACT` keeps its content. A typed material with content that does not match its format still fails with `failed to parse input`. A policy that reads the content of such an `ARTIFACT` sees an empty object. A policy with a `valid_input` rule reports it as skipped. A policy without one can pass with no message. This also applies to a damaged JSON file.
- Why: a policy with no kind applies to `ARTIFACT`, and some of these policies read only `chainloop_metadata` (for example `upstream-check`). The CLI cannot know which policies read the content. Before this change, a policy that read the content of a non-JSON `ARTIFACT` could not run, because `att add` failed.
- Rejected: a failure for each non-JSON `ARTIFACT` (a policy that reads only metadata then stops `att add`, also with `gate: false`). A list of material kinds in `upstream-check` (then no `ARTIFACT` can use it).
- Deciders: migmartri
- Source: recorded directly, 2026-11-23, [#3843](https://github.com/chainloop-dev/chainloop/pull/3843)
- Code: verified: `GetEvaluableContent` in `pkg/attestation/crafter/api/attestation/v1/crafting_state.go`. The CLI decodes the first JSON value, as before, so a file of JSON lines keeps its first value. Only a failed decode gives the empty object.

### ATT-006: After init, the organization of the run comes before the repository config
For `add`, `push`, `status`, and `reset` with local state, the organization in the local attestation state comes before the repository config. The order is `--org`, `CHAINLOOP_ORGANIZATION`, the local attestation state, the repository config, and the saved default. `init` reads the repository config and not the local state. With remote state (`--attestation-id`), the commands do not read the local state. When the repository config gives a different organization than the local state, the CLI logs the organization that it uses. The API token check applies only when the CLI uses the organization of the repository config.
- Why: the local state records the organization where `init` made the run. A later command that uses a different organization fails with "workflow run not found". R-003 of issue-3063-attestation-repo-config puts the file before the saved default only, not before the organization of a run.
- Rejected: the repository config before the local state (#3518). After `init --org`, the next commands then use the organization of the file, and they do not find the run.
- Deciders: migmartri
- Source: recorded directly, 2026-11-30, [#3862](https://github.com/chainloop-dev/chainloop/pull/3862), for [#3861](https://github.com/chainloop-dev/chainloop/issues/3861). It keeps [#2823](https://github.com/chainloop-dev/chainloop/pull/2823) and corrects [#3518](https://github.com/chainloop-dev/chainloop/pull/3518), within R-003 and R-004 of [issue-3063-attestation-repo-config](../specs/issue-3063-attestation-repo-config.md).
- Code: verified: `resolveAttestationOrganization` in `app/cli/cmd/attestation.go`. The tests `TestAttestationOrganizationPrecedence` and `TestAttestationLocalStateOrganizationOverRepository` in `app/cli/cmd/attestation_test.go` show the order.

Not shown: 6 smaller decisions of [issue-3063-attestation-repo-config](../specs/issue-3063-attestation-repo-config.md).

## Non-Confirmed

None.

## Superseded

None.

## Open conflicts

None.
