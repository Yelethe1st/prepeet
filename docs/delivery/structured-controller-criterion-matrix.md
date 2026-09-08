# Structured interview controller: criterion matrix

Verified 2026-09-08 against code, migrations, tests, published artifacts,
configuration and the live execution path. The criteria are
[structured-interview-controller.md](../architecture/structured-interview-controller.md)'s
own twenty-one, in document order.

## Four counts, kept apart

Collapsing these is how "implemented" gets reported as "working".

| Count | Meaning | Today |
|---|---|---|
| **Implemented in code** | The behaviour exists, on the path a session takes, and tests exercise it | **20 of 21** |
| **Integrated and reachable** | A production caller or a person can reach it | **18 of 21** |
| **Configured for runtime** | Real configuration would exercise it | **0 of 21** |
| **Demonstrated by a completed interview** | Observed in a session that ran | **0 of 21** |

The last two columns have one cause, stated once. `make controller-readiness`
checks five prerequisites, and by the state of the registry and the
environment none is met:

```text
NOT  A published plan at the current schema
NOT  An explicitly selected model route
NOT  A capability profile for that route
NOT  A verified qualification record for that route
NOT  The rollout admits practice
```

That list is the runbook's own, held by its unit tests. In the shell this
matrix was written from, the command itself could not reach a database
(`password authentication failed for user "prepeet_app"`), so the run above
is not an observed one; the environment and registry facts it would report
are verified separately below.

Every published plan is schema 1.0, `ParsePlan` requires 2.0, the rollout
stage defaults to `current-only`, and so every session runs the uncontrolled
loop. The controller is complete enough to run and nothing runs it. That is a
different statement from the last matrix, which said the same words about a
controller that could not hold a conversation past its opening question.

## Matrix

"Code" means the criterion's requirement is met on the live path, not that
some code exists. "Reachable" means a production caller reaches it.

| # | Criterion | Code | Tests | Reachable | Runtime | Demonstrated | Evidence | Blocker and owner |
|---|---|---|---|---|---|---|---|---|
| 1 | Turns assembled by a versioned end-of-turn policy | yes | yes | yes | no | no | `turns.py`, `turn.go`, shared `turn-assembly.json` | plan approval |
| 2 | Push-to-talk, silence, explicit-done, accommodation pacing | yes | yes | yes | no | no | `InterviewSurface.tsx` done control, `candidate.done_answering`, turn modes | plan approval |
| 3 | Pinned plan defines stages, coverage, limits, reserve, fallbacks, obligations | yes | yes | **no** | no | no | `plan.go`; five v2 plans in `artifacts-proposed/`, digests pinned below | **plan approval**, named non-author approver |
| 4 | Runtime state reconstructable from snapshot plus events | yes | yes | yes | no | no | `foldedState`, `Resume`; tampered-snapshot test | plan approval |
| 5 | Agent restart loses no position, duplicates no heard question | yes | yes | yes | no | no | `pending_directive`, `_resume_owed_speech`, abandoned-speech release | plan approval |
| 6 | Typed proposal bound to epoch, cursor, digest | yes | yes | yes | no | no | `proposal.go`; `_authorize` re-reads before every proposal | plan approval |
| 7 | Nothing spoken before Go validates and durably accepts | yes | yes | yes | no | no | `_offer`; `directive_integration_test.go` | plan approval |
| 8 | Refusals by stable reason code | yes | yes | yes | no | no | `proposal.go`, 29 codes | plan approval |
| 9 | Authoritative stage, coverage, obligation, time context | yes | yes | yes | no | no | `context.go`: schedule, obligations owed, must-wrap-up, allowed actions | plan approval |
| 10 | Required opportunities scheduled fairly, unreached keep a reason | yes | yes | yes | no | no | `scheduler.go`, eight named rules | plan approval |
| 11 | Coverage never a hidden score; every item carries its reason | yes | yes | yes | no | no | `ReviewScreen.tsx`, `ResultsScreen.tsx`, `coverageLedger` | none for the surfaces |
| 12 | Time, pause, reserve, overrun, deadline enforced outside the model | yes | yes | yes | no | no | `deadline.go`, `DeadlineWorkflow` registered in the worker | plan approval |
| 13 | Barge-in stops/ducks TTS, records only what was heard | yes | yes | yes | no | no | `barge_in.py` attenuates; persona `interruption` field | provider selection for the audio path |
| 14 | All endings converge on one idempotent seal | yes | yes | yes | no | no | `complete.go`; deadline and retake origins produced | plan approval |
| 15 | Provider failure follows a pinned, plan-aware, measured fallback | yes | yes | yes | no | no | `_second_route`, route on every turn | provider selection |
| 16 | Practice and screening explicit and isolated through every hop | yes | yes | yes | yes | n/a | `scope()`; `internal/isolation` | none |
| 17 | Screening disclosures and equivalent opportunities | yes | yes | yes | no | no | obligations enforced; `equivalence.go`; `EquivalenceScreen.tsx` | plan approval |
| 18 | Corrections preserve acted-on and final-evaluation versions | yes | yes | yes | no | no | `HeardDigest`, `acted_on_digest` | plan approval |
| 19 | Accessibility survives reconnect and agent restart | yes | yes | yes | no | no | captions and alternative path as interaction policy, read on every projection | plan approval |
| 20 | Latency, cost, coverage, fairness monitored with rollback | yes | yes | yes | no | no | `metrics.go`, migrations 0074/0075, `opsctl controller metrics`; fairness is DEC-19's opportunity measure | revisit DEC-19 before production |
| 21 | All provider routes pass the same contract tests | partial | yes | **no** | no | no | `qualify.py`, shared `qualification-checks.json`, readiness prerequisite | **provider selection**, then a run of the suite |

Row 21 is partial for one reason, and it is not code: the route DEC-22
chose has not been run through the suite, which costs provider calls.

## Delivered in this pass

Fourteen commits from `78fd263`. In the order they were found to matter:

- The agent could not hold a conversation past its opening question: it
  froze the projection at room-join and every later proposal was refused
  stale. Fixed, with the fake that can tell a frozen agent from a live one.
- The rollout stage decided nothing; now the projection is withheld under it
  and a proposal refuses under it, so rolling back takes effect.
- The agent assembles turns; the server maps each boundary to the signal the
  agent saw; an explicit "Done answering" control exists end to end.
- Ducking lowers the voice, and a persona can ask for it. Captions slow the
  voice and widen the silence. The alternative path makes a pause a pause.
- Required disclosures are controller obligations: the plan must give them
  words, the fold remembers them, the validator refuses to move on or end
  without them, and the agent delivers them without a model.
- The scheduler states its eight rules; follow-ups and declines are ledger
  facts the validator and the scheduler both read.
- A restarted worker resumes from the snapshot and speaks the directive still
  owed; speech a dead worker left in flight is released.
- The hard deadline is a durable timer. Deadline and retake endings have
  producers. A seal race no longer hands the loser the winner's receipt.
- The acted-on digest is the transcript as heard at the cursor, comparable
  with the seal's.
- The fallback ladder has its second rung, gated on a qualification record.
- The qualification suite exists in both languages' terms; a compliant route's
  record verifies in Go.
- Eight of nine measures are stored, checked against the objectives on every
  seal, and read by `opsctl controller metrics` with a rollback lever.
- Coverage is never shown as a fraction, in either surface.

## The exact bytes awaiting approval

An approval covers bytes, not filenames. These moved in this pass: every
proposed plan now carries the words for the disclosures it names, because a
plan that owes a disclosure it cannot speak owes an interview that cannot
end. A test fails if any digest moves again. The correct response to that
failure is a fresh approval, never an updated constant.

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
exactly the bytes above, no more than thirty days old. The committed
evaluation report was regenerated over these bytes by the harness, which is
automation; the approval is not. Then the five files move from
`artifacts-proposed/plan/` to `artifacts/plan/` and `contentctl` runs.

### Provider selection

Decided provisionally for development by DEC-22, which names the variables to
set. `PREPEET_LLM_PROVIDER` and `PREPEET_LLM_MODEL` are unset. An `OPENAI_API_KEY`
exists in the local environment and a provider selection does not, and the
difference is the point: choosing a route commits cost and data processing
under terms ADR-0019 requires and DEC-10 leaves open. No provider call has
been made and no cost has been incurred. Once selected, the route is
qualified with `python -m prepeet_ai.evals.qualify`, which costs provider
calls, and the record's path goes in `PREPEET_LLM_QUALIFICATION`.

### Fairness

Decided provisionally by DEC-19: opportunity fairness, measured on every seal
and read by `opsctl controller metrics`; outcome fairness undefined, no
demographic data held. Revisit before a screening campaign runs for a real
employer. See
[fairness-measurement.md](../architecture/fairness-measurement.md).

## Not delivered

- A browser flow to draft, pin and open a campaign. The API exists; the web
  application has no screen for it, so the marker that says which plans run
  the controller is read by nobody yet.
- Outcome fairness. None is defined, and no demographic data is held or
  inferred; DEC-19 says so and is revisited before production.
- A real route through the qualification suite.

## Commands and results

```text
go build ./...                                     clean
go test ./...                                      pass
go test -tags integration ./...                    pass
uv run pytest -q                                   541 passed
pnpm vitest run                                    816 passed, 115 files
make lint-go / lint-py / lint-web / lint-contracts clean
make check-docs                                    every link resolves
make controller-readiness                          could not connect from this shell; see above
```

Mutation checks in this pass, each failing a named test: dropping the
projection refresh, letting a failed refresh overwrite the projection,
dropping the stale retry, dropping the projection gate, dropping the proposal
gate, asking the model on every recognition, a fresh id on a citation,
dropping the completion kind, holding recognitions back, ignoring the
persona's interruption mode, honouring a persona that asked for disabled,
ducking without attenuating, restoring the coverage fraction, dropping the
per-item reason, believing a tampered snapshot, never releasing abandoned
speech, never serving the owed directive, dropping the agent's rehydration,
sealing every ending as the interviewer's, dropping the receipt's cursor
comparison, dropping the reserve filter, never blocking an ending on an owed
disclosure, accepting a paraphrase, never blocking a stage exit, never
recording the disclosure fact, the scheduler ignoring declines, the Go
assembler ignoring the turn mode, the Python assembler ignoring it, every
boundary folding to an explicit done, the heard digest ignoring the cursor,
captions changing nothing, trying the fallback route with no budget, the
verifier accepting nine of ten, the suite never noticing an injection, never
counting a skipped disclosure, the reader ignoring a breach, never writing
the outcomes.
