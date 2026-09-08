# Structured interview controller: criterion matrix

Verified 2026-09-06 against code, migrations, tests, published artifacts,
configuration and the live execution path. The criteria are
[structured-interview-controller.md](../architecture/structured-interview-controller.md)'s
own twenty-one, in document order.

## Four counts, kept apart

Collapsing these is how "implemented" gets reported as "working".

| Count | Meaning | Today |
|---|---|---|
| **Implemented in code** | The behaviour exists and tests exercise it | **18 of 21** |
| **Integrated and reachable** | A production caller or a person can reach it | **17 of 21** |
| **Configured for runtime** | Real configuration would exercise it | **0 of 21** |
| **Demonstrated by a completed interview** | Observed in a session that ran | **0 of 21** |

The last two columns have one cause and it is stated once rather than
twenty-one times. `make controller-readiness` reports **4 of 4 prerequisites
unmet**:

```
NOT  A published plan at the current schema
NOT  An explicitly selected model route
NOT  A capability profile for that route
NOT  The rollout admits practice
```

Every published plan is schema 1.0, `ParsePlan` requires 2.0, so `boundPlan`
fails, `ControllerContext` errors, the agent swallows it, and every session runs
the uncontrolled loop. The controller is complete enough to run and nothing runs
it.

## Matrix

| # | Criterion | Code | Tests | Reachable | Runtime | Demonstrated | Evidence | Blocker and owner |
|---|---|---|---|---|---|---|---|---|
| 1 | Turns assembled by a versioned end-of-turn policy | yes | yes | yes | no | no | `turn.go`; `turn_test.go` | plan approval, QUA-04 approver |
| 2 | Push-to-talk, silence, explicit-done, accommodation pacing | yes | yes | yes | no | no | `interactionPolicy`; `controller_context_integration_test.go` | plan approval |
| 3 | Pinned plan defines stages, coverage, limits, reserve, fallbacks | yes | yes | **no** | no | no | `plan.go`; five v2 plans in `artifacts-proposed/`, digests pinned | **plan approval**, named non-author approver |
| 4 | Runtime state reconstructable from snapshot plus events | yes | yes | yes | no | no | `runtime.go`, migration 0065 | plan approval |
| 5 | Agent restart loses no position, duplicates no heard question | yes | yes | yes | no | no | `directive.go`, migration 0066 | plan approval |
| 6 | Typed proposal bound to epoch, cursor, digest | yes | yes | yes | no | no | `proposal.go`; `conversation.py` `_authorize` | plan approval |
| 7 | Nothing spoken before Go validates and durably accepts | yes | yes | yes | no | no | `_controlled`/`_offer`; `directive_integration_test.go` | plan approval |
| 8 | Refusals by stable reason code | yes | yes | yes | no | no | `proposal.go`, 24 codes | plan approval |
| 9 | Authoritative stage, coverage, obligation, time context | yes | yes | yes | no | no | `context.go`; `GetControllerContext` | plan approval |
| 10 | Required opportunities scheduled fairly, unreached keep a reason | yes | yes | yes | no | no | `coverage.go` | plan approval |
| 11 | Coverage never a hidden score; every item carries its reason | yes | yes | yes | no | no | `CoverageBrief`; `ReviewScreen.tsx` | plan approval |
| 12 | Time, pause, reserve, overrun, deadline enforced outside the model | yes | yes | yes | no | no | `deadline.go` | plan approval |
| 13 | Barge-in stops/ducks TTS, records only what was heard | yes | yes | partial | no | no | `bargein.go`, `barge_in.py`, shared decision table | LiveKit glue unexercised; provider selection |
| 14 | All endings converge on one idempotent seal | yes | yes | yes | no | no | `complete.go`; `seal_convergence_integration_test.go` | plan approval |
| 15 | Provider failure follows a pinned, plan-aware, measured fallback | yes | yes | yes | no | no | `model.py` `_fallback` | plan approval |
| 16 | Practice and screening explicit and isolated through every hop | yes | yes | yes | yes | n/a | `scope()`; `internal/isolation` | none |
| 17 | Screening disclosures and equivalent opportunities | yes | yes | **yes** | no | no | `equivalence.go`, `GET /campaigns/{id}/equivalence`, `EquivalenceScreen.tsx` | plan approval for the interviews it measures |
| 18 | Corrections preserve acted-on and final-evaluation versions | yes | yes | yes | no | no | `redo.go`, `ActedOnDigest` | plan approval |
| 19 | Accessibility survives reconnect and agent restart | yes | yes | yes | no | no | `TestExtendedThinkingTimeSurvivesARestart` | plan approval |
| 20 | Latency, cost, coverage, fairness monitored with rollback | partial | yes | partial | no | no | `metrics.go`, migrations 0068/0070/0072/0073; `rollout.go` | **fairness governance**, product with legal; dashboards not built |
| 21 | All provider routes pass the same contract tests | partial | yes | **no** | no | no | `capability.go`, typed `CapabilityMismatch`, `CheckRevision` | **provider selection**, DEC-10 terms owner |

## Delivered since the last matrix

- **Campaign-equivalence UI.** `EquivalenceScreen.tsx` and
  `/campaigns/[id]/equivalence`. Three-valued status with no derived boolean,
  every finding's cause in plain language, unreadable sessions shown rather
  than dropped, twelve tests including an axe pass. Criterion 17 moves from
  reachable-by-nobody to reachable.
- **Capability profiles.** Typed `CapabilityMismatch` with six named reasons,
  provider separated from route id, `CheckRevision` for silent revision drift,
  usage reporting made a core feature, local capacity required of local routes
  and refused for cloud ones.
- **Rollout controls.** Five stages, default `current-only`, `MaySpeak()` as
  the single gate every speech path asks, screening behind five individually
  named conditions of which fairness measurement is one.
- **Readiness runbook.** `make controller-readiness` /
  `opsctl controller`, which reports what is missing and cannot make it not
  missing.
- **Pinned approval bytes.** The five digests below are asserted by a test.

## The exact bytes awaiting approval

An approval covers bytes, not filenames. A file edited after somebody approved
it is a different artifact wearing an approval it never received, so these are
pinned and a test fails if any moves. The correct response to that failure is a
fresh approval, never an updated constant.

| Artifact | Version | Digest |
|---|---|---|
| `plan/shape_behavioural` | 2.0.0 | `sha256:8cf7e6dec0233b7d0e272dc1dd7614265724301dd09f2def991dc95e16a7cb82` |
| `plan/shape_case` | 2.0.0 | `sha256:4dd3d48172a70d9dc7a373f5976ed126e717d9fe5cd9837ee4eba824c0667720` |
| `plan/shape_panel` | 2.0.0 | `sha256:5077c57e88f95437930104e8faeaf1c927ee0c971631ed3126845f297b768003` |
| `plan/shape_screen` | 2.0.0 | `sha256:529020c8b34065ca1663419eb282d9082749dfcb5fb71d2a6015fd602aaf4746` |
| `plan/shape_technical` | 2.0.0 | `sha256:365bce83bd744d203b5c6c355b4e72b1d86981b478b288ea0fabd9e06e7d0880` |

## What is still required from a person

### Plan publication

A named approver who is not the author, plus an evaluation report covering
exactly the bytes above, no more than thirty days old. Then the five files move
from `artifacts-proposed/plan/` to `artifacts/plan/` and `contentctl` runs.

### Provider selection

`PREPEET_LLM_PROVIDER` and `PREPEET_LLM_MODEL` are unset. An `OPENAI_API_KEY`
exists in the local environment and a provider selection does not, and the
difference is the point: choosing a route commits cost and data processing
under terms ADR-0019 requires and DEC-10 leaves open. The information needed is

- the provider (`anthropic`, `openai`, `openai-compatible`, `huggingface`, or a
  local endpoint);
- the exact model revision to qualify against;
- confirmation that zero-retention, no-training, UK/EU terms are signed;
- the approved modes, which should be practice only to begin with.

No provider call has been made and no cost has been incurred.

### Fairness governance

Unresolved. Reported as `blocked_by_governance`, never as passed. See
[fairness-measurement.md](../architecture/fairness-measurement.md). Screening
rollout stays behind it, enforced by `ScreeningGates.FairnessMeasurementApproved`
rather than by convention.

## Not delivered

- The qualification suite (item 3). The capability contract it would run
  against exists; the harness does not.
- Operational dashboards and the non-demographic quality monitoring (item 5).
  The metrics they would read exist in `loop_metrics`; nothing renders them.
- Capability enforcement at the dispatch point, which is in the Python agent.
- The rollout policy's deployment configuration and its call sites: `rollout.go`
  decides correctly and nothing consults it yet.

## Commands and results

```
git show --stat 01d5621                            both loader fixes present
go build ./...                                     clean
go test ./...                                      pass
uv run pytest -q                                   432 passed
pnpm vitest run                                    754 passed, 111 files
pnpm typecheck                                     clean
pnpm lint                                          0 errors, 1 pre-existing warning
make lint-contracts                                no errors
make lint-go                                       clean
make check-docs                                    721 links resolve
make check-api                                     no baseline yet
make controller-readiness                          4 of 4 unmet, exit 1
```

Mutation checks this round, each failing a named test: rendering indeterminate
as a pass, collapsing the finding causes, filtering out unreadable sessions,
dropping the reason code, accepting revision drift, dropping usage reporting
from the core features, letting a cloud route claim hardware, collapsing two
mismatch reasons, letting shadow speak, letting practice reach screening,
skipping the screening gates, falling through an unknown rollout stage to
driving, and ignoring tenant scope.

### Flaky, not failing

`internal/candidate`'s `TestTheWholeUploadPathStoresAVersionedRecordedCV` times
out under the full integration suite's container load and passes in 56s in
isolation. Untouched by this work and tracked separately from deterministic
failures, of which there are none.
