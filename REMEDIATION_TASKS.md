# Remediation tasks

From [AUDIT_REPORT.md](AUDIT_REPORT.md). Ordered so that security comes first, then the safety net
(stricter gates and the logging that makes failures visible), then structural refactors, then
readability, then documentation. Every refactor preserves behaviour; a change that would alter
behaviour is logged as a new task flagged "behaviour change: needs confirmation" rather than made.

Each task is done only when `make lint`, the type checkers, every test suite and `make build` pass.

## Security

- [x] **T-01: Move the Go toolchain to 1.26.11** · Done: `go.mod` now says 1.26.11 and the build image is `golang:1.26.11-alpine` by digest; `make audit` no longer lists any reachable standard-library advisory (36 before), and lint, build, `test-go`, `check-images` and `cover-go` (80.7%) pass.
  - Finding: M2 (36 reachable standard-library advisories)
  - Severity: High · Effort: S
  - Files: `services/platform/go.mod`, `services/platform/Dockerfile`
  - Acceptance: `make audit` reports no reachable standard-library advisory; the Dockerfile's
    build image is a 1.26.11 image pinned by digest (`make check-images` passes); build and every
    Go suite pass.
  - Depends on: nothing

- [x] **T-02: Scan for committed secrets in CI** · Done: `make check-secrets` runs gitleaks v8.28.0 from its image pinned by digest (new tool, justified: no scanner existed, and running the image installs nothing on the host). Full history: 39 findings, all false positives, allowed by path for generated code and by exact fingerprint for 10 reviewed test fakes. Proven to fail on a token planted in a throwaway clone. CI job `secrets` fetches the whole history, because a shallow clone misattributes the reviewed fakes.
  - Finding: M5
  - Severity: Medium · Effort: S
  - Files: `Makefile`, `.github/workflows/ci.yml`
  - Acceptance: `make check-secrets` fails on a planted credential and passes on the tree; CI runs it.
  - Depends on: nothing

## Safety net

- [x] **T-03: Clear the ESLint warnings and fail on any new one** · Done: the five unused variables are gone by rewriting, not suppressing (an unused import removed, two fixtures build the object and delete the absent field); `pnpm lint` now runs with `--max-warnings 0`. `make lint-web` passes, and the candidate layout browser spec (26) passes on the rewritten fixture.
  - Finding: R3, M4
  - Severity: Low · Effort: S
  - Files: `apps/web/e2e/candidate-fixtures.ts`, `apps/web/src/features/campaigns/DecisionPanel.tsx`,
    `apps/web/src/features/privacy/ImprovementConsents.test.tsx`, `apps/web/package.json`
  - Acceptance: `make lint-web` reports 0 warnings and is configured to fail on a warning.
  - Depends on: nothing

- [x] **T-04: Add staticcheck to the Go lint gate** · Done: `make lint-go` runs staticcheck v0.8.2 (pinned; new tool, justified: Go had no linter beyond vet) with the integration tag. 33 findings fixed: dead code removed (two pacing wrappers, three unused `caller` helpers), two dead stores in `platform/id`, a test that compared an expression with itself rewritten to compare two builds, deprecated `GetSwagger` and `Value.Emit` replaced, five struct literals made conversions. One kept and marked: the unwired omissions (T-20, needs confirmation).
  - Finding: R3, M4
  - Severity: High · Effort: M
  - Files: `Makefile`, any Go file staticcheck flags
  - Acceptance: `make lint-go` runs a pinned staticcheck and passes; each finding is fixed, or kept
    with a reason in the code if it is deliberate.
  - Depends on: T-01

- [x] **T-05: Log the best-effort writes that fail** · Done: `bestEffort` logs a skipped write at warning level by operation name (tested both ways); the four silent sites in the API adapters use it, and the worker now logs its email sender stopping. Also found and fixed: neither `main` set its scrubbing, trace-correlated logger as slog's default, so package-level slog calls (the privacy adapter's already) wrote unscrubbed text; both now do. This changes log output only. A stale comment that said a failure was "logged" when it was discarded is corrected.
  - Finding: C1, M3
  - Severity: Medium · Effort: S
  - Files: `cmd/api/interview_adapter.go`, `cmd/api/screening_adapter.go`, `cmd/worker/main.go`
  - Acceptance: every discarded error on a write path in the audit's C1 list emits a structured
    warning naming the operation; behaviour (not failing the request) is unchanged; a test proves a
    failed write is logged.
  - Depends on: nothing

- [x] **T-06: Keep size and nesting from getting worse** · Done: ruff now enforces McCabe complexity at 37 (today's worst, `evals/qualify.py` `qualify`) and ESLint `max-depth` at 3. Two test files nested to depth 4; they were flattened rather than the ceiling raised (`architecture.test.ts` now states each boundary through one `forbiddenImports` helper, `dead-classes.test.ts` filters instead of nesting), with every assertion unchanged. Go has no equivalent without a new linter beyond T-04's.
  - Finding: R2, R4
  - Severity: Medium · Effort: S
  - Files: `apps/web/eslint.config.mjs`, `services/intelligence/pyproject.toml`
  - Acceptance: ESLint fails on nesting deeper than the current worst and ruff on McCabe complexity above the
    current worst, so the existing ceiling cannot rise. (Go has no such check without a new
    dependency; T-04 is its lint step.)
  - Depends on: T-03

## Structure

- [x] **T-07: One caller resolver for the HTTP handlers** · Done: `internal/api/caller.go` answers the three questions handlers ask (`signedIn`, `authorize`, `authorizeIn`); 53 inline blocks and the three `(string, failure, bool)` helpers now use them, rewritten by pattern so only the exact shapes changed. Five sites in `auth.go` keep reading the token because they act on the session itself (re-authenticate, revoke, switch workspace, describe it), not to identify the caller. No test changed; `internal/api`, isolation and `cmd/api` suites pass.
  - Finding: S4
  - Severity: Medium · Effort: M
  - Files: `services/platform/internal/api/*.go`
  - Acceptance: a single `authentication` method resolves the session to a principal; the ten
    `caller` helpers and the inline `sessionTokenFromContext` plus `Lookup` pairs use it; every
    `internal/api` test passes unchanged.
  - Depends on: T-04

- [x] **T-08: Split `cmd/api/interview_adapter.go` by concern** · Done: 99 declarations moved verbatim into seven files by concern (adapter core 696 lines, results 652, events 263, controller 634, coverage 761, pacing 277, grounding 160), proven by a check that each declaration's text appears exactly once, unchanged. One test read the adapter's source by file name; it now searches the package, so a move cannot blind it. Lint and both `cmd/api` suites pass.
  - Finding: S2
  - Severity: High · Effort: M
  - Files: `services/platform/cmd/api/interview_adapter.go` and new files in the same package
  - Acceptance: no file over 1,000 lines; code moved, not changed (`git diff --stat` shows only
    moves plus imports); every `cmd/api` suite passes.
  - Depends on: T-05

- [x] **T-09: Split `internal/api/interviews.go` by concern** · Done: 132 declarations moved into four files (core 638 lines, views 695, timeline 497, results 555), each declaration's text present exactly once; the only difference is gofmt re-aligning a block of one-line methods. The file's own description comment is kept at the top of `interviews.go`. No test changed; `internal/api` and isolation suites pass.
  - Finding: S2
  - Severity: High · Effort: M
  - Files: `services/platform/internal/api/interviews.go` and new files in the same package
  - Acceptance: no file over 1,000 lines; code moved, not changed; every `internal/api` test passes.
  - Depends on: T-07

- [x] **T-10: Make the error-to-response mapping a table** · Done: `failed` went from 251 lines to 59. The 29 domain refusals and four identity refusals are two ordered tables (`domainRefusals`, `identityRefusals`), each entry one cause and only what differs; the five whose words come from the error carry an `explain` function. Order is preserved, including the rate limit, cooldown and validation checks between the tables, and every explanatory comment moved with its entry. No test changed; `internal/api`, isolation and `cmd/api` pass.
  - Finding: R2 (`internal/api/auth.go:414 failed`, 251 lines)
  - Severity: Medium · Effort: M
  - Files: `services/platform/internal/api/auth.go`
  - Acceptance: `failed` under 60 lines; every mapping expressed once in a table; every
    `internal/api` test passes unchanged, including the per-code tests.
  - Depends on: T-09

- [x] **T-11: Name the long parameter lists** · Done: `directiveFrom` takes one `directiveRow` instead of 15 positional values; the four sqlc row types it is built from have identical columns, so each converts directly (`directiveFrom(directiveRow(row))`). Interview unit and directive integration tests pass. The other long lists (`seal` and `decisionFrom` at 10) are left: each is a single internal call site, and a struct there would only rename the arguments.
  - Finding: R2, smell "long parameter lists" (`internal/interview/directive.go:262 directiveFrom`, 15)
  - Severity: Low · Effort: S
  - Files: `services/platform/internal/interview/directive.go`
  - Acceptance: `directiveFrom` takes a named row type instead of 15 positional values; tests pass.
  - Depends on: nothing

- [x] **T-12: Break the process entry points into named steps** · Done: the API's `main` went from 289 lines to 28, the worker's from 413 to 66, each now a sequence of named steps whose bodies moved unchanged (checked: every removed line reappears verbatim except the intended rewrites). The worker's nested defers became pushes onto a stop stack that `main` unwinds at exit, in the order the defers ran. A shutdown smoke test against the local stack caught a hang the suites could not: a value receiver on `run` captured the empty stack, so nothing stopped and `pool.Close` waited forever. Fixed with a pointer receiver and pinned by a unit test; both binaries now start, serve and exit 0 exactly as the unmodified build does. Two moved blocks exceed the ADR-0027 size limits (`buildHandler`, `serveTaskQueues`) and carry reasoned exceptions; three stale exceptions were tightened away.
  - Finding: R2 (`cmd/worker/main.go:54 main` 413 lines, `cmd/api/main.go:52 main` 289)
  - Severity: Medium · Effort: M
  - Files: `services/platform/cmd/worker/main.go`, `services/platform/cmd/api/main.go`
  - Acceptance: each `main` under 80 lines, delegating to named construction functions; build and
    every `cmd` suite pass.
  - Depends on: T-08

## Readability

- [x] **T-13: Flatten the deepest Go functions** · Done: `ValidateAssessment` (154 lines, depth 6) is a 35-line driver over five checks run in their original order, so the first error reported is unchanged; a map it built and never read is gone. `MeasureLoop` (233 lines, depth 5) is a 26-line driver over a `loopFold` that names the state carried between events, one method per kind of event. `apply` (110 lines, depth 6) delegates the transcript segment to `applyFinalSegment`, and the obligation bookkeeping both branches repeated is one helper. All now within ADR-0027's limits; six exceptions tightened away. Interview and evaluation suites pass, unit and integration.
  - Finding: R4 (`runtime.go:216 apply` and `assessment.go:127 ValidateAssessment` at depth 6,
    `metrics.go:227 MeasureLoop` at 5)
  - Severity: Medium · Effort: M
  - Files: `internal/interview/runtime.go`, `internal/evaluation/assessment.go`,
    `internal/interview/metrics.go`
  - Acceptance: each at nesting depth 4 or less by extraction and early return; tests pass unchanged.
  - Depends on: T-04

- [x] **T-14: Flatten the deepest Python functions** · Done: `extract_evidence`'s sentence splitting and per-sentence classification are `_sentences` and `_classify`, and `_kept`'s refusal rules are `_answer_problem`, each moved unchanged with its comments; both functions are now within depth 4. `make lint-py` passes and the suite is unchanged: 818 passed, 92.93% coverage.
  - Finding: R4 (`evaluation/evidence.py:75 extract_evidence` and `coaching/rewrite.py:223 _kept` at
    depth 6)
  - Severity: Medium · Effort: S
  - Files: `services/intelligence/src/prepeet_ai/evaluation/evidence.py`,
    `services/intelligence/src/prepeet_ai/coaching/rewrite.py`
  - Acceptance: each at depth 4 or less; `make lint-py` and `make cover-py` pass.
  - Depends on: T-06

- [x] **T-15: Split the three largest React components** · Done: `DeliveryBody` 505 → 164 lines, `InterviewSurface` 641 → 298, `LiveScreen` 556 → under 273. Sections, single-concern hooks and the phase notices moved unchanged into sibling files (`DeliverySections.tsx`, `InterviewSurfaceParts.tsx`, `LiveScreenParts.tsx`). The live connection's body became `startLiveConnection`, a plain function the screen's effect calls with its original dependencies, because the React hooks linter rightly refuses a hook that writes to refs it is handed. All 1,371 web tests pass unedited, coverage 96.84 → 96.88%, and the 320px layout spec passes. `Wizard` (302 lines) was not one of the three and is left as found.
  - Finding: R2, S2 (`InterviewSurface` 641 lines, `LiveScreen` 556, `DeliveryBody` 505)
  - Severity: Medium · Effort: L
  - Files: `apps/web/src/features/live/InterviewSurface.tsx`, `apps/web/src/features/live/LiveScreen.tsx`,
    `apps/web/src/features/delivery/DeliveryScreen.tsx`
  - Acceptance: no component function over 300 lines; rendered output unchanged (every existing test
    passes unedited, browser suite passes); coverage unchanged or higher.
  - Depends on: T-03

- [x] **T-16: Name the pacing defaults** · Done: the silence tolerance, maximum answer length and flush window are `defaultSilenceToleranceMS`, `defaultMaximumAnswerMS` and `defaultFlushAfterDoneMS` in `cmd/api/interview_pacing.go`, each with what it governs, worded to agree with the domain's own field docs. Values unchanged; lint and `cmd/api` tests pass.
  - Finding: S6
  - Severity: Low · Effort: S
  - Files: `services/platform/cmd/api/interview_adapter.go` (or its split successor)
  - Acceptance: the default silence tolerance, maximum answer length and flush window are named
    constants with a comment each; tests pass.
  - Depends on: T-08

- [x] **T-17: Remove or justify the empty Python workflows package** · Kept, with reason: the binding architecture brief names `workflows` in the Python service's planned layout (`docs/architecture/architecture-and-implementation-brief.md` lines 153 and 165), and the package's docstring says it lands with its own ticket, like its siblings did. Removing it would drift from a binding document without an ADR, so the audit's M4 note is withdrawn for it.
  - Finding: M4
  - Severity: Low · Effort: S
  - Files: `services/intelligence/src/prepeet_ai/workflows/__init__.py`
  - Acceptance: removed if nothing imports or documents it as a planned location; otherwise kept
    with the reason recorded here.
  - Depends on: nothing

- [x] **T-18: Shared test data builders** · Done: `apps/web/src/test/builders.ts` (`anInterviewSession`, typed from the contract, config merged rather than replaced) is adopted by the wizard and prepare suites, replacing six full literals with the fields each test cares about. `internal/interview/interviewtest` (`Practice`, with an optional `Blueprint`) builds a practice session with a fresh identifier every time and is adopted by the interview store suite and two `cmd/api` erasure suites, each keeping its own blueprint name so no assertion changed. The builder has its own tests. Web, interview and `cmd/api` suites pass, and so does the boundary check.
  - Finding: T3 (PLT-10's open box)
  - Severity: Low · Effort: L
  - Files: new builder packages per deployable
  - Acceptance: one shared builder per language for the most-repeated fixture (a practice session in
    Go, an interview session in web tests), adopted by at least two suites each.
  - Depends on: T-15

## Found while working

- [x] **T-20: The results page never shows what an evaluation is missing**
  - **Behaviour change: confirmed by the owner** on 2026-12-05. Done: `Results` places the list in
    `view.Omissions`, the `lint:ignore` marker is gone, and
    `cmd/api/results_omissions_integration_test.go` proves a priced-out delivery analysis reaches the
    response with its stage, reason and retryability. The HTTP layer and the results screen already
    rendered the list, so nothing else changed.
  - Finding: discovered by staticcheck in T-04 (SA4010)
  - Severity: Medium · Effort: S
  - Files: `services/platform/cmd/api/interview_results.go` (`Results`; it moved there in T-08)
  - What: `Results` built the list of evaluation stages that were omitted and why (EVL-07's
    "what is missing and why"), then never assigned it to the view, so `omissions` was always empty
    on the wire and the results page never showed it.

- [x] **T-21: Telemetry fails to flush on every shutdown** · Done: the providers own their exporters and shut them down while flushing; the extra exporter shutdowns afterwards were what failed, on every exit. They are removed. A test with an in-process OTLP receiver proves a clean shutdown flushes the buffered span and reports nothing, and fails on the old code with the logged error. The worker's shutdown smoke test now exits without it.
  - Finding: discovered by T-12's shutdown smoke test; present in the unmodified build too
  - Severity: Medium · Effort: S
  - Files: `platform/telemetry`, `cmd/api/main.go`, `cmd/worker/main.go`
  - What: both binaries log `telemetry did not flush: gRPC exporter is shutdown` on every
    exit, so the spans that describe a shutdown are likely lost, which the shutdown comment says
    is the thing to avoid.
  - Acceptance: a clean shutdown flushes without error; a test proves the shutdown is called once.

## Documentation

- [x] **T-19: Record the audit's outcome** · Done: `AUDIT_REPORT.md` has an After section measured on a clean worktree of `aebc719`, comparing every metric and changed status; PLT-10's builders box is closed.
  - Finding: all
  - Severity: Low · Effort: S
  - Files: `AUDIT_REPORT.md`, `docs/delivery/tickets/02-platform-foundation.md`
  - Acceptance: an "After" section compares every metric and status; PLT-10 and PLT-11 notes updated
    where a task closed part of them.
  - Depends on: every other task

No task-tracking tool is attached to this session, so this file is the tracker.
