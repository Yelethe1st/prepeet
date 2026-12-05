# ADR-0026: The Go toolchain stays on the latest patch release, and an old one blocks a deploy

**Status:** Proposed  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** None  
**Superseded by:** None

## Context

The code-quality audit of 2026-12-04 found 36 standard-library vulnerabilities reachable from this code,
all fixed in Go 1.26.11, while `go.mod` pinned 1.26.0. Remediation task T-01 moved the toolchain and
the build image to 1.26.11, so the immediate exposure is closed.

The cause is still in place. `tools/vulncheck` deliberately reports standard-library advisories without
failing, because a new Go patch would otherwise fail every unrelated pull request on the day it ships.
That reasoning is sound for pull requests. Its effect was that nothing ever made anyone move: the
toolchain fell eleven patch releases behind without a single red build.

## Decision

1. **Pull requests keep reporting without failing** on standard-library advisories, as now.
2. **A scheduled job on `main` runs weekly** (and can be run by hand). When `govulncheck` reports a
   reachable standard-library advisory, it opens or updates one pull request that bumps the `go`
   directive in every `go.mod` and the digest-pinned `golang` build image together.
3. **A deploy is refused** when a reachable standard-library advisory has had a fixed Go release
   available for more than 14 days. The deploy job runs the same `tools/vulncheck` with a `--deploy`
   policy that reads the fix's release date.
4. **The toolchain and the build image move together**, checked by a test in `tools/` that fails when
   the `go` directive and the Dockerfile's `golang` tag disagree.

## Alternatives considered

**Gate pull requests on standard-library advisories.** Rejected for the reason `tools/vulncheck`
already gives: unrelated work would fail on release day.

**Rely on a dependency bot alone.** It opens the pull request but does not stop a deploy built on an old
toolchain. The deploy gate is the part that makes falling behind visible.

## Consequences

- Positive: falling behind becomes a red deploy within two weeks, not an audit finding months later.
- Negative: an urgent deploy can be blocked by a toolchain bump. The bump pull request is normally
  already open by then, and the override is an explicit, logged flag on the deploy job.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| A Go patch breaks the build | The bump goes through the full suite like any pull request |
| The override becomes a habit | Each use is logged in the deploy output and reviewed in the monthly operations check |

## Reversibility and migration

Trivial: remove the schedule and the deploy policy.

## Validation

- The scheduled job opens a bump pull request when run against a deliberately old toolchain in a test
  branch.
- The deploy job refuses a build whose toolchain has a reachable advisory fixed more than 14 days
  earlier, proven by `tools/vulncheck`'s tests.
