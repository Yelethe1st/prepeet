# ADR-0027: Go gets the same lint strength as Python and the web, and its size can only shrink

**Status:** Proposed  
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
3. **Add a size ratchet in `tools/`**, written against `go/ast` the way the audit's own analyser was:
   - function length, nesting depth and parameter count are measured for hand-written, non-test code;
   - each limit starts at today's worst value, stored in a checked-in baseline file;
   - the check fails when any value exceeds its baseline, and lowers the baseline automatically when
     the worst case improves, so the ceiling only moves down;
   - no file may exceed 1,000 lines, matching T-08 and T-09's acceptance.
4. **Generated code is excluded** by the same rules the coverage gate already uses.

The ratchet is in-repo rather than a new linter runner because the codebase already prefers small,
documented tools over dependencies (`tools/vulncheck`, `tools/contract-check`), and because a ratchet
needs the stored baseline that general linters do not keep.

## Alternatives considered

**golangci-lint as one runner for everything.** A reasonable choice and the most common one. Not
chosen now because T-04 already wires `staticcheck` directly, and switching runners mid-remediation is
churn with no new check gained. Revisit if a third or fourth linter is needed.

**Fixed limits (for example, 60 lines per function).** Rejected: hundreds of existing functions would
fail at once, and the gate would be disabled rather than obeyed. The ratchet gets to the same place
without stopping work.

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
