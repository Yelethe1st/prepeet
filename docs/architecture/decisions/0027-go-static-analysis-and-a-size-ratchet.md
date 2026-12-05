# ADR-0027: Go gets the same lint strength as Python and the web, and its size can only shrink

**Status:** Accepted  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** None  
**Superseded by:** None

## Context

The audit found Go checked only by `gofmt` and `go vet`, while Python runs ruff (with docstring rules)
and mypy, and the web runs ESLint with zero warnings allowed. It also found 230 Go functions over 40
lines, 15 nested deeper than three levels, 12 files over 600 lines, and best-effort writes that discard
their errors without a log line.

Remediation task T-04 adds a pinned `staticcheck` to `make lint-go`, which covers unused code, dead
stores and deprecated calls. Two gaps remain: nothing checks for errors that are dropped, and nothing
stops functions or files growing.

## Decision

1. **T-04's pinned `staticcheck` is the base** and stays as it lands.
2. **Add `errcheck`**, pinned like `staticcheck`, run by `make lint-go`. A deliberate discard is written
   as an assignment to `_` with a comment saying why, which is already this codebase's habit for the
   best-effort writes T-05 is making visible.
3. **Add a size ratchet, `tools/golimits`**, written against `go/ast` the way the audit's own analyser
   was. It measures code lines per function (comment and blank lines excluded, because this codebase
   documents why at length), nesting depth and parameters per function, and physical lines per file:
   - **new code is held to fixed limits:** 60 code lines, nesting 3 (matching the web's ESLint
     max-depth from T-06), 6 parameters, 1,000 lines per file (matching T-08 and T-09);
   - **code already over a limit is a named exception** in `tools/golimits/baseline.json`, at its size
     when the ratchet was adopted (94 at adoption), and may shrink but never grow. Functions are keyed
     by package, receiver and name, so moving one between files keeps its exception;
   - **an exception looser than its code fails too.** After a refactor, `make limits-tighten` lowers
     and removes exceptions in the same commit. It never adds or raises one; that is a hand edit with
     a reason, which review then sees.
4. **Generated code is excluded** by the same rules the coverage gate already uses.

The ratchet is in-repo rather than a new linter runner because the codebase already prefers small,
documented tools over dependencies (`tools/vulncheck`, `tools/apicompat`), and because a ratchet
needs the stored baseline that general linters do not keep.

## Alternatives considered

**golangci-lint as one runner for everything.** A reasonable choice and the most common one. Not
chosen now because T-04 already wires `staticcheck` directly, and switching runners mid-remediation is
churn with no new check gained. Revisit if a third or fourth linter is needed.

**Fixed limits alone.** Rejected: 94 existing functions would fail at once, and the gate would be
disabled rather than obeyed. Fixed limits for new code plus exceptions for existing code gets to the
same place without stopping work.

**A single ceiling at today's worst value.** The first draft of this ADR. Rejected in implementation:
with `cmd/worker.main` at 303 code lines as the ceiling, every other function could grow to 303
unnoticed. Per-function exceptions bound each function at its own size.

## Consequences

- Positive: dropped errors and growing functions fail the build, matching the Python and web gates.
- Positive: every refactor in T-08 to T-13 tightens the ceiling permanently.
- Negative: the baseline file changes in refactoring commits, which reviewers need to expect.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| The baseline is raised by hand to get a change through | The tool refuses an increase unless the baseline file's exceptions section gains a named entry with a reason, which review then sees |
| errcheck noise on deferred `Close` calls | Configure its standard exclusions once, documented in the Makefile beside the pin |

## Reversibility and migration

Cheap: remove the targets. No code depends on the tools.

## Validation

- `make lint-go` fails on an unchecked error, a function longer than its baseline, and a 1,001-line
  file, each proven by a test fixture in `tools/`.
- The baseline file shows a falling worst case across T-08 to T-13.
