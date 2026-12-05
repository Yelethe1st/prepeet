# Code quality audit

Audited 2026-12-04 at commit `9c1b441`, across the whole repository: the Go control plane
(`services/platform`), the Python intelligence service (`services/intelligence`) and the Next.js web
application (`apps/web`). Generated code (`packages/generated`, `*/db/*.gen.go`, `api.gen.*`), applied
migrations, the `/screens` prototype and committed screenshot baselines were read but are out of scope
for change.

Evidence was gathered with the repository's own gates (`make lint`, `make check-boundaries`,
`make audit`, `make build`, `make cover-py`, `make cover-web`, `make cover-go`) and with three
throwaway analysers that measure function length, nesting depth and parameter count from each
language's own syntax tree (Go `go/ast`, TypeScript's compiler API, Python `ast`). Generated files and
tests are excluded from the structural measurements.

## Executive summary

**Overall health: 7 / 10.** This is a disciplined codebase with unusually strong correctness and
safety engineering: row-level security proven adversarially, append-only records enforced by trigger,
contract-first APIs with drift gates, 96.8% web and 92.9% Python coverage, and documentation that
explains why. What holds it back is size concentrated in a few places and a Go lint gate far weaker than
the Python and web ones.

**Top five issues**

1. **Reachable Go standard-library vulnerabilities (High, security).** `make audit` reports 36
   advisories reachable from this code, all fixed in Go 1.26.11; `go.mod` pins 1.26.0 and the audit is
   deliberately not gated on the standard library.
2. **Go linting is `gofmt` and `go vet` only (High).** No staticcheck, no unused-code detection, no
   complexity or length limit, against ruff plus mypy for Python and ESLint for the web.
3. **Two god files in the Go API (High).** `cmd/api/interview_adapter.go` is 3,385 lines and
   `internal/api/interviews.go` 2,391; together they hold most of the practice and screening interview
   surface.
4. **Duplicated caller resolution in every HTTP handler (Medium).** The session-token lookup is written
   out 64 times in `internal/api`, plus ten `caller` helpers in two different shapes.
5. **Long, deeply nested functions in all three services (Medium).** 230 Go, 166 TypeScript and 65
   Python functions exceed 40 lines; the worst are a 413-line `main`, a 251-line error mapper, a
   641-line React component and several functions nested six levels deep.

## Results

| # | Criterion | Status | Severity | Evidence |
|---|---|---|---|---|
| R1 | Intention-revealing names | ✅ Pass | Low | No `utils`/`helper`/`manager`/`misc` files in any language; names follow the domain (`recordAdjustments`, `ImprovementPermitted`, `foldCaptions`). |
| R2 | Small, focused functions | ❌ Fail | Medium | Over 40 lines: Go 230 of 1,964, TS 166, Python 65 of 424. Over 80: Go 41, TS 78, Python 22. Worst: `cmd/worker/main.go:54 main` 413 lines, `cmd/api/main.go:52 main` 289, `internal/api/auth.go:414 failed` 251, `internal/api/server.go:121 NewServer` 249, `internal/interview/metrics.go:227 MeasureLoop` 233; `apps/web/src/features/live/InterviewSurface.tsx:44` 641, `LiveScreen.tsx:152` 556, `delivery/DeliveryScreen.tsx:211 DeliveryBody` 505; `services/intelligence/src/prepeet_ai/agent/worker.py:356 _live_providers` 259. Part of each Go and Python count is explanatory comment, which this codebase uses heavily and deliberately. |
| R3 | Formatter and linter enforced | ⚠️ Partial | High | Web: ESLint (Next presets) and Prettier in CI, 0 errors, 5 warnings (unused variables). Python: ruff (incl. docstrings) and mypy, clean. Go: `gofmt` and `go vet` only (`Makefile:385`). No length or complexity rule in any language. |
| R4 | Simple, shallow nesting, early returns | ⚠️ Partial | Medium | Nesting over 3: Go 15, TS 1, Python 11. Deepest: `internal/interview/runtime.go:216 apply` and `internal/evaluation/assessment.go:127 ValidateAssessment` (6), `metrics.go:227 MeasureLoop` (5); `evaluation/evidence.py:75 extract_evidence` and `coaching/rewrite.py:223 _kept` (6). Early returns are the norm elsewhere. |
| R5 | Comments explain why | ✅ Pass | Low | Pervasive "why" comments; no commented-out code, no TODO/FIXME/HACK found by syntax-shaped search across all three services. |
| S1 | Separation of concerns | ✅ Pass | Low | Ports declared in `internal/api` and implemented in `cmd/api` (ADR-0005); features never import features (`make check-boundaries` passes); sqlc for data access. |
| S2 | Single responsibility, no god files | ❌ Fail | High | Go files over 600 lines: 12. `cmd/api/interview_adapter.go` 3,385, `internal/api/interviews.go` 2,391, `internal/identity/service.go` 946. Python over 600: 6 (`agent/model.py` 1,253, `agent/conversation.py` 1,141). TS over 400: 9 (`interview/Wizard.tsx` 1,031, `delivery/DeliveryScreen.tsx` 1,025). |
| S3 | Low coupling, one-way dependencies | ✅ Pass | Low | Module boundary gate passes; generated contracts are the only shared types. |
| S4 | No meaningful duplication | ⚠️ Partial | Medium | `presented := sessionTokenFromContext(ctx)` plus `identity.Lookup` written out 64 times in `internal/api` (18 in `interviews.go` alone); ten `caller(ctx)` helpers in two signatures (`appeals.go:79`, `evidence_bank.go:83`, `improvement_consents.go:68`, ...). |
| S5 | Predictable layout | ✅ Pass | Low | Each deployable documents its layout in its README; one pattern per concern. |
| S6 | No magic numbers, config centralised | ⚠️ Partial | Low | Configuration is centralised (`platform/config`), and most tunables are named constants. Pacing defaults are inline literals in `cmd/api/interview_adapter.go` `interactionPolicies` (2,000 ms, 180,000 ms, 1,500 ms). |
| C1 | Deliberate error handling | ⚠️ Partial | Medium | No empty catch blocks or bare `except: pass`. Best-effort writes discard errors with a reason in the function comment but no log line, so failures are invisible in production: `cmd/api/interview_adapter.go:2301` (`recordCoverage`), `:2963`, `:1585`, `cmd/api/screening_adapter.go:390` (`fulfilGrantedAccommodations`), `cmd/worker/main.go:446` (the email sender's exit error). |
| C2 | Validation at boundaries | ✅ Pass | Low | OpenAPI-generated strict server validates every request body; database CHECK constraints and triggers back the domain rules; configuration validated in `platform/config.Load`. |
| C3 | Edge cases | ✅ Pass | Low | Empty, missing and unassessable states are first-class in tests; dates formatted in UTC; concurrency covered (`TestConcurrentCompletionsConvergeOnOneSeal`, version-guarded transitions). |
| C4 | Side effects minimised, no shared mutable state | ✅ Pass | Low | Package-level maps are read-only tables; the one module-level mutable map (`apps/web/src/lib/rtc/grant.ts:26`) is documented and reset for tests. |
| T1 | Unit tests for core logic | ✅ Pass | Low | 818 Python, 1,371 web, and Go unit suites for every module. |
| T2 | Integration and end-to-end tests | ✅ Pass | Low | Go integration suites against real PostgreSQL, LocalStack and a Temporal dev server; Playwright against the built app at 320px and desktop; a cross-plane extraction test. |
| T3 | Readable, deterministic, fast tests | ⚠️ Partial | Low | Readable and named as sentences. Determinism: the object-store integration tests have timed out under Docker load on a developer machine; some web error-state tests need 10-second timeouts because of query retries. Test data defaults are per-file helpers, not shared builders (PLT-10). |
| T4 | Testable code | ✅ Pass | Low | Dependencies are interfaces injected at construction; time and room clients are swappable in tests. |
| T5 | Tests run in CI | ✅ Pass | Low | `.github/workflows/ci.yml` runs every suite with coverage floors, migrations, contracts, browser tests, audit and image builds. |
| M1 | README covers setup, run, test, architecture | ✅ Pass | Low | Root README (getting started, layout, conventions, boundaries, the red-green loop) plus one per deployable. |
| M2 | Dependencies minimal, pinned, not vulnerable | ⚠️ Partial | High | Lockfiles pin exactly (`pnpm-lock.yaml`, `uv.lock`, `go.sum`) and images are digest-pinned. 36 reachable Go standard-library advisories (fixed in 1.26.11, `go.mod` pins 1.26.0). Python and web production dependencies: no known vulnerabilities. |
| M3 | Logging and observability | ⚠️ Partial | Medium | Structured logging (slog), OpenTelemetry traces and metrics. Gap: the silent best-effort writes in C1. |
| M4 | No dead code or stale flags | ⚠️ Partial | Low | `services/intelligence/src/prepeet_ai/workflows/__init__.py` is a placeholder package nothing imports. Go has no unused-code detector to say more (R3). 5 unused variables flagged by ESLint. |
| M5 | Security basics | ⚠️ Partial | Medium | No secrets in the tree; every query parameterised through sqlc; least privilege by row-level security and revoked grants. No secret scanning in CI. |

## Baseline metrics

| Metric | Go | Python | Web |
|---|---|---|---|
| Lint errors | 0 (`gofmt`, `go vet`) | 0 (ruff) | 0 |
| Lint warnings | not measured (no linter) | 0 | 5 |
| Type errors | 0 (compiler) | 0 (mypy, 57 files) | 0 (tsc) |
| Tests | 2,274 test functions in 34 packages (1,560 without the integration tag) | 818 passed | 1,371 passed in 172 files |
| Pass rate | 100% | 100% | 100% |
| Coverage | 80.7% of hand-written code (floor 80) | 92.93% (floor 80) | 96.84% statements, 92.22% branches (floor 95/90) |
| Vulnerable dependencies | 36 reachable standard-library advisories | 0 | 0 |
| Build | passes | passes | passes |

Boundary check and migrations: pass. Go coverage sits 0.7 points above its floor, so a change that
adds untested Go code is close to failing the build; the floor itself is a gate, not a target.

The baseline run surfaced one test of my own from earlier the same day that collided with a shared
fixture and failed in the full package run (`internal/candidate`); it was fixed in `d243687` before
these numbers were taken. Browser suite (Playwright): 214 passed, 22 skipped (width-specific), after the six stale macOS register baselines were regenerated earlier the same day.

## Strengths worth preserving

- **Safety by construction.** Isolation is a database property proven by adversarial tests, not a
  convention; append-only records are enforced by trigger and revoked privilege; a catalogue-driven test
  covers every candidate table without being told about it.
- **Contract-first.** One OpenAPI document generates Go and TypeScript; CI refuses breaking changes to
  the HTTP, event and RPC contracts.
- **Tests that name invariants.** Test names state the rule (`TestAnInterviewerWhoCameBackLeavesTheEndingTheCandidates`), and the coverage floors are real gates.
- **Documentation of why.** Exported code says which rule it enforces; decisions are recorded in a DEC
  register and ADRs, and deviations from the design are written down.
- **Honest failure states.** Every screen has its error and empty states, worded for the person.

## After

Re-measured on 2026-12-05 at commit `aebc719`, in a clean worktree of that commit so that other
sessions' uncommitted work in the shared checkout could not affect a number. Same gates, same
analysers. Between the two measurements, two other sessions also committed work (ADR-0027's
errcheck and size ratchet, ADR-0028's principal middleware, ICT work); where a number moved
because of theirs rather than a remediation task, it says so.

**Overall health: 8 / 10** (was 7). The security finding is closed, the Go lint gate went from
`vet` alone to vet plus staticcheck plus errcheck plus a size ratchet, both god files are gone, the
handler duplication is gone, and the three worst nested functions in each language are flat. What
keeps it from higher: many long functions remain (they are now held from growing rather than
shrunk), Go coverage sits closer to its floor, and one behaviour change waits on a decision (T-20).

### Metrics, before and after

| Metric | Before | After |
|---|---|---|
| Go reachable standard-library advisories | 36 | 0 (Go 1.26.11) |
| Go lint | `gofmt`, `go vet` | + staticcheck, errcheck, size ratchet; 0 findings |
| Web lint warnings | 5 | 0, and any warning now fails |
| Python lint | clean | clean, plus McCabe ceiling |
| Secret scanning | none | gitleaks over full history in CI; 0 findings |
| Go tests | 2,274, all pass | 2,294, all pass |
| Python tests | 818, all pass | 844, all pass (new tests from other sessions) |
| Web tests | 1,371, all pass | 1,371, all pass, none edited by the refactors |
| Go coverage | 80.7% (floor 80) | 80.1% (floor 80) |
| Python coverage | 92.93% | 92.98% |
| Web coverage | 96.84% / 92.22% branches | 96.89% / 92.26% branches |
| Largest Go file | 3,385 lines | 946 lines |
| Go files over 600 lines | 12 | 17 (the two god files became eleven files of 160 to 761) |
| Go functions over 80 lines | 41 | 36 |
| Go functions nested deeper than 3 | 15 | 12 |
| Longest Go `main` | 413 lines | 66 lines |
| Go error mapper `failed` | 251 lines | 59 lines |
| Session lookup copies in `internal/api` | 64 | 5, each acting on the session itself |
| Largest React component | 641 lines | 302 (`Wizard`, not in scope) |
| Python deepest nesting | 6 | 5 |
| Build | passes | passes |

### Statuses, before and after

| # | Criterion | Before | After | What changed |
|---|---|---|---|---|
| R2 | Small, focused functions | ❌ | ⚠️ | The worst offenders split (T-10, T-12, T-13, T-14, T-15); size can no longer grow (T-06, ADR-0027); many long functions remain. |
| R3 | Formatter and linter enforced | ⚠️ | ✅ | staticcheck (T-04), errcheck and size ratchet (ADR-0027), ESLint warnings fail (T-03). |
| R4 | Shallow nesting | ⚠️ | ⚠️ | The depth-5 and depth-6 functions flattened (T-13, T-14) and ceilings set (T-06); 12 Go and 10 Python functions still exceed 3. |
| S2 | No god files | ❌ | ⚠️ | Both god files split by concern (T-08, T-09); several 600 to 950-line files remain. |
| S4 | No meaningful duplication | ⚠️ | ✅ | One caller resolver (T-07). |
| S6 | No magic numbers | ⚠️ | ✅ | Pacing defaults named (T-16). |
| C1 | Deliberate error handling | ⚠️ | ✅ | Best-effort writes log their failures (T-05); errcheck holds the line (ADR-0027). |
| M2 | Dependencies not vulnerable | ⚠️ | ✅ | Go 1.26.11 (T-01). |
| M3 | Logging and observability | ⚠️ | ✅ | Scrubbed logger is the slog default (T-05); shutdown no longer reports a false flush failure (T-21). |
| M4 | No dead code | ⚠️ | ✅ | Dead wrappers, helpers and stores removed (T-04); the empty `workflows` package is a planned location (T-17). |
| M5 | Security basics | ⚠️ | ✅ | Secret scanning (T-02). |
| T3 | Deterministic tests, builders | ⚠️ | ✅ | Shared builders in web and Go (T-18); a fixture collision fixed (`d243687`). |

Every other criterion was ✅ before and still is.

### Found along the way

- **A real bug, left for a decision (T-20).** The results page has never shown which evaluation
  stages were omitted and why: the list is built and never put in the response. Fixing it changes
  what candidates see, so it is marked in the code and blocked on your confirmation.
- **A shutdown hang the suites could not see.** Splitting the worker's `main` (T-12) briefly made the
  worker hang on exit; a smoke test against the local stack caught it before commit, and a unit test
  now pins the cause.
- **A logger promise that was not kept.** Package-level slog calls wrote unscrubbed text to stderr
  because neither `main` installed its scrubbing logger as the default (T-05).
