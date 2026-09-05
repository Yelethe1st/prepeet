# Structured interview controller: criterion matrix

Verified 2026-09-05 against code, migrations, tests, published artifacts and
the live execution path. The criteria are
[structured-interview-controller.md](../architecture/structured-interview-controller.md)'s
own twenty-one, in document order.

## How to read the columns

Four different questions, deliberately kept apart, because collapsing them is
how "implemented" gets reported as "working".

- **Code** the behaviour exists and is exercised by tests.
- **Tests** unit and integration suites pass against real databases.
- **Runtime** a production caller reaches the code with real configuration.
- **Live** observed in a completed session.

The **Live** column is empty for every row and has one cause, stated once here
rather than twenty-one times: all five published plan artifacts are plan schema
1.0, `interview.ParsePlan` requires 2.0, so `boundPlan` fails, `ControllerContext`
returns an error, the agent's `fetch_context` swallows it, and every session
runs the uncontrolled loop. The controller is complete enough to run and no
session runs it.

## Matrix

| # | Criterion | Code | Tests | Runtime | Live | Evidence | Blocker |
|---|---|---|---|---|---|---|---|
| 1 | Turns assembled by a versioned end-of-turn policy | yes | yes | yes | no | `turn.go` `AssembleTurns`, `PacingPolicyVersion`; `turn_test.go` | dormant controller |
| 2 | Push-to-talk, silence, explicit-done, accommodation pacing deterministic | yes | yes | yes | no | `turn.go`, `interactionPolicy` in `interview_adapter.go`; `controller_context_integration_test.go` | dormant controller |
| 3 | Pinned plan defines stages, coverage, limits, reserve, fallbacks | yes | yes | **no** | no | `plan.go` `ParsePlan`; five v2 plans in `artifacts-proposed/` | **publication approval** |
| 4 | Runtime state reconstructable from snapshot plus events | yes | yes | yes | no | `runtime.go` `Fold`/`Resume`, migration 0065; `runtime_store_integration_test.go` | dormant controller |
| 5 | Agent restart loses no position, duplicates no heard question | yes | yes | yes | no | `directive.go` `ClaimForSpeech`, migration 0066; `directive_integration_test.go` | dormant controller |
| 6 | Every model output a typed proposal bound to epoch, cursor, digest | yes | yes | yes | no | `proposal.go`, `ProposalSchemaVersion`; `conversation.py` `_authorize` | dormant controller |
| 7 | Nothing spoken before Go validates and durably accepts | yes | yes | yes | no | `_controlled`/`_offer` in `conversation.py`; `directive_integration_test.go` | dormant controller |
| 8 | Stale, prohibited, repeated, compound, out-of-plan refused by code | yes | yes | yes | no | `proposal.go` 24 refusal codes; `proposal_test.go` | dormant controller |
| 9 | Model receives authoritative stage, coverage, obligation, time context | yes | yes | yes | no | `context.go` `Project`; `interviews.go` `GetControllerContext` | dormant controller |
| 10 | Required opportunities scheduled fairly, unreached keep a reason | yes | yes | yes | no | `coverage.go`, `UnreachedReason`; `coverage_test.go` | dormant controller |
| 11 | Coverage never a hidden score; every item carries its process reason | yes | yes | yes | no | `CoverageBrief.UnreachedReason`; `ReviewScreen.tsx` | dormant controller |
| 12 | Time, pause, reserve, overrun, deadline enforced outside the model | yes | yes | yes | no | `deadline.go` `StandingOf`; `deadline_test.go` | dormant controller |
| 13 | Barge-in stops/ducks TTS, records only what was heard | yes | yes | partial | no | `bargein.go`, `barge_in.py`, shared decision table | LiveKit glue unexercised |
| 14 | All endings converge on one idempotent server seal | yes | yes | yes | no | `complete.go` `Seal`; `seal_convergence_integration_test.go` | dormant controller |
| 15 | Provider failure follows a pinned, plan-aware, measured fallback | yes | yes | yes | no | `model.py` `_fallback`, `fallbacksFor`; `test_model_resilience.py` | dormant controller |
| 16 | Practice and screening explicit and isolated through every hop | yes | yes | yes | n/a | `scope()` routing; `internal/isolation` suite | none |
| 17 | Screening delivers disclosures and equivalent opportunities | yes | yes | yes | no | `equivalence.go`, `CampaignEquivalence`, `GET /campaigns/{id}/equivalence` | **no UI**; dormant controller |
| 18 | Corrections preserve acted-on and final-evaluation versions | yes | yes | yes | no | `redo.go`, `ActedOnDigest`; `transcript_integration_test.go` | dormant controller |
| 19 | Accessibility survives reconnect and agent restart | yes | yes | yes | no | `interactionPolicy` resolved per request; `TestExtendedThinkingTimeSurvivesARestart` | dormant controller |
| 20 | Latency, cost, coverage, fairness monitored with rollback | partial | yes | partial | no | `metrics.go`, migrations 0068/0070/0072/0073 | **fairness governance**; no dashboards; no rollout flags |
| 21 | All provider routes pass the same contract tests | partial | yes | **no** | no | `capability.go` `QualifyRoute` with no production caller | **no provider selection** |

**Implemented: 18 of 21.** Criteria 3, 20 and 21 are not implemented. Criterion
17 is implemented and unreachable by a human.

**Operationally demonstrated: 0 of 21.** No session has run through the
controller.

## The three blockers, precisely

### Plan publication (criterion 3)

Not work. The five schema-2.0 plans exist, validate against `ParsePlan`, and
are tested. A plan is a material change type under
[`publication-policy.json`](../../services/intelligence/evals/publication-policy.json):
publishing one needs an evaluation report covering its exact bytes, no more
than thirty days old, and a named approver who is not the author.

Writing those records would name an approver for an approval that never
happened, which is the thing the policy's pre-gate list exists to refuse. So
the files stay in `artifacts-proposed/` and this stays blocked.

**To unblock:** a named person runs the evaluation and approves. The change is
then moving five files into `artifacts/plan/` and running `contentctl`.

### Provider selection (criterion 21)

`PREPEET_LLM_PROVIDER` is unset, so `ModelConfig.from_env` answers `None` and
the scripted interviewer runs. An `OPENAI_API_KEY` exists in `.env` and no
provider selection does.

Selecting a provider is a decision with cost and data-processing consequences.
ADR-0019 admits a cloud route only under zero-retention, no-training, UK/EU
terms, and DEC-10's signed provider terms remain open. Choosing one and
spending against a key that happens to be present is not a decision to make on
somebody's behalf.

**To unblock:** name the provider and model, confirm the terms are signed, then
the qualification suite runs against it.

### Fairness governance (criterion 20)

See [fairness-measurement.md](../architecture/fairness-measurement.md). Five
decisions block outcome fairness, and the first of them, whether the criterion
means opportunity or outcome, blocks the rest. The platform holds no
protected-characteristic data and was built not to.

**This criterion must be reported as `blocked_by_governance`, never as passed.**
Screening rollout stays blocked behind it.

## Defects found while verifying

Two, both severe, both invisible in the repository and reachable only through a
deploy. Fixed in `01d5621`.

1. **The loader validated before checking whether an artifact was already
   published.** A validator tightened after publication refused artifacts the
   registry had already accepted, on every later deploy. `ParsePlan` was
   tightened to require schema 2.0 while all five plans stayed at 1.0, so
   `contentctl` broke and nothing in the repository could see it: the loader's
   own integration test runs the real directory and passes no validators.

2. **`LoadDirectory` stopped at the first failure.** Files walk in sorted
   order, so `plan/` failing took `policy/` and `rubric/` with it. A fresh
   environment would have ended with a catalogue, no plans, no rubric and no
   policy, and the deploy log would have shown one error rather than three
   missing artifact types.

## Corrections to earlier reporting in this work

- **Criterion 3 was reported as needing plan authoring.** The plans were
  already authored under `artifacts-proposed/` by ICT-05. Only the approval was
  ever missing.
- **Criterion 20 was reported as met.** Cost, fairness and rollback were all
  absent. Cost is now implemented; the other two are not.
- **Usage was coalesced to zero on read.** That made a route reporting nothing
  look like the cheapest available rather than the one nobody can account for.
  Corrected in `d9c84da`: nullable end to end, with a count of unreported
  attempts beside the totals so a floor cannot be read as a total.

## Not delivered

Named plainly rather than folded into the rows above.

- Campaign-equivalence UI. The API is authorized, tested and truthful; no
  screen renders it.
- Route capability profiles enforced before dispatch. `QualifyRoute` and
  `VerifyProfile` exist with no production caller.
- The qualification suite itself.
- Rollout flags (`current-only` through `structured-general`), admission
  control, tenant-aware concurrency.
- Dashboards and alerts.
- Non-demographic quality monitoring: recognition confidence, correction rates,
  false cutoffs, route quality.
- Any end-to-end proof, which criterion 3 blocks.

## Commands run

```
go build ./...                                                    clean
go test ./...                                                     pass
go test -tags integration -timeout 12m ./internal/... ./cmd/...    pass, one flake
uv run pytest -q                                                  432 passed
make lint-contracts                                               no errors
make lint-go                                                      clean
make check-docs                                                   718 links resolve
make check-api                                                    no baseline yet
pnpm vitest run                                                   742 passed, 110 files
pnpm lint                                                         0 errors
pnpm typecheck                                                    clean
```

The flake is `internal/candidate`'s `TestTheWholeUploadPathStoresAVersionedRecordedCV`,
which passes in isolation in 56s and times out under the full suite's container
load. Untouched by this work.

## Worktree

Clean at the start of this work. No unrelated pre-existing changes were
present, and none were left untouched.
