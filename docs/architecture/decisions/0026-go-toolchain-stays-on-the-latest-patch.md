# ADR-0026: The Go toolchain stays on the latest patch release, and an old one blocks a deploy

**Status:** Accepted  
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

## Implementation notes

Built as decided in `tools/vulncheck`, the `audit-go-deploy`, `toolchain-fix` and `toolchain-bump` make
targets, and `.github/workflows/toolchain.yml`, with these readings recorded:

- **The fix's release date is the advisory's publication date.** `govulncheck`'s report carries each
  advisory's OSV `published` time and nothing about Go release dates, and the Go download index has no
  dates either. Go's standard library advisories are published when the fixing release ships, so the
  two are the same day in practice, and where they differ the advisory is the later one, which makes
  the gate slightly more lenient rather than stricter. An advisory with no readable date refuses the
  deploy rather than being read as recent.
- **"More than 14 days" is exclusive of the fourteenth day.** A fix exactly 14 days old still deploys.
- **The flag is `-deploy`, not `--deploy`,** because the tool uses Go's standard flag package, which
  accepts both spellings. The override is `-override "<reason>"`, set through `DEPLOY_OVERRIDE`; it is
  printed as an `OVERRIDE` line naming the advisories and the reason. It covers the toolchain only: a
  called dependency vulnerability refuses a deploy with or without it, as it refuses every pull request.
- **Only `services/platform/go.mod` and its Dockerfile move.** The decision says "every `go.mod`", but
  every CI job installs Go from `services/platform/go.mod` (`setup-go`'s `go-version-file`), and the
  other modules' `go 1.25` and `go 1.26` lines are language minimums compiled by that same toolchain.
  Moving them would change nothing that runs. The agreement test is
  `TestTheToolchainAndTheBuildImageAgree` in `tools/vulncheck`, run by `make test-tools`.
- **The bump resolves the image digest itself,** through `docker buildx imagetools inspect`, because a
  hand-copied digest is the line most likely to be wrong, and refuses a version that is not a patch
  release or a digest that is not `sha256:<hex>`.
- **A pull request opened with the default `GITHUB_TOKEN` does not start CI.** GitHub does not let that
  token trigger other workflows. The workflow uses a `TOOLCHAIN_BUMP_TOKEN` secret when one is set and
  falls back to the default token otherwise, in which case closing and reopening the pull request starts
  CI. The secret is not configured yet.
- **No deploy job exists yet to call the gate.** Production deployment arrives with ADR-0024, and its
  deploy step must run `make audit-go-deploy` before anything ships. Until then the gate is a target an
  operator runs, which is recorded here so ADR-0024's implementation does not miss it.
- **The first validation is still owed.** The workflow has not yet been run against a deliberately old
  toolchain on a test branch, because that run happens on GitHub after a push. The deploy refusal is
  proven by `tools/vulncheck`'s tests.
