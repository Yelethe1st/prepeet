# ADR-0025: Production runs a practice-only profile until screening is genuinely close

**Status:** Accepted  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** None  
**Superseded by:** None

## Context

The product is a practice tool for its owner and their students first. Screening, campaigns,
invitations, recruiter review, appeals and tenant administration are built and tested, and the
specification was written for regulated employer screening from the start.

Running the screening surface in production carries obligations that practice does not: DEC-11's
per-jurisdiction disclosure and appeal rights, ICT-15's equivalent-opportunity and fairness monitoring,
QUA-04's second approver, recruiter-facing availability expectations, and the infrastructure posture
those imply. Some of that is already gated (nothing in SCR or REV reaches a real candidate before
DEC-11). What is missing is one clear statement of what production runs now, and a switch that makes
it true by construction rather than by nobody having created an employer tenant yet.

## Decision

**Two named operating profiles, `practice` and `screening`, chosen by `PREPEET_PROFILE`.** Production
runs `practice` until the exit conditions below are met. Local, CI and preview default to `screening` so
every path stays exercised.

Under `practice`:

- Operations tagged `recruiting` or `tenant` in the OpenAPI document answer 404 from a strict
  middleware that reads the profile once at startup. The decision is made from the contract's tags, so
  a new recruiting endpoint is covered without anyone remembering to add it.
- Creating or starting a session in screen mode is refused with a stable error code.
- The worker does not register screening-only workflows.
- The web application hides recruiter and tenant-admin navigation, reading the profile from the
  capability response it already uses, not from a second flag.

Unchanged under `practice`: practice consent, recording choice, deletion, data rights, sub-processor
disclosure for model and speech providers, and every isolation guarantee. Nothing is deleted. Screening
code, tests and CI keep running so the profile switch stays a configuration change.

**Infrastructure follows the profile.** `practice` runs on
[ADR-0024](0024-one-host-in-germany-until-a-trigger-says-otherwise.md)'s single host, with recovery
objectives stated plainly to students.

### Exit conditions for `screening` in production

All of these, each recorded where it belongs:

1. DEC-11 closed for every jurisdiction a pilot employer recruits in.
2. ICT-15 done, including an appeal exercised end to end.
3. The REL screening release gate passed.
4. A new ADR revisiting ADR-0024's hosting for screening's availability and assurance needs.
5. QUA-04's second approver in place for plans and rubrics used in screening.

## Implementation notes

Built as decided, with these readings recorded:

- **Where it lives.** `PREPEET_PROFILE` is read by `platform/config` (`Profile`, default
  `screening`; an unknown value stops the process). The gate is `profileGate` in
  `internal/api/operating_profile.go`, the outermost strict middleware, so an employer operation is
  not found before anything authenticates the caller. The surface is read from the embedded
  contract's tags once per process, and an operation with no tag stops the server.
- **The session view.** Under `practice` the current-user response leaves out every capability that
  only `recruiting` or `tenant` operations require, so the web's capability-gated navigation hides
  recruiter and workspace links without a second flag and without a web change. A capability that
  some practice operation also needs is kept.
- **Screen-mode sessions.** Both are created and started only through `recruiting` operations, so the
  gate answers 404 first. Behind it, the two adapters that create and start a screen-mode session
  refuse with `SCREENING_NOT_OFFERED` (403) before touching any store. That code joins others the
  handlers already return outside the contract's `ErrorCode` enum; that enum's drift predates this
  ADR.
- **The worker.** It registers no screening-only workflow today. Composition, grace, deadline,
  evaluation and extraction all serve practice. There is nothing to switch off yet. The first
  screening-only workflow must be registered behind the profile.
- **Both profiles in CI.** Everything that depends on the profile is tested under both: the gate,
  the served router, the session view and the adapters. The full suite is not run twice; that would
  double CI to re-run code the profile does not touch.
- **Production.** No production deploy configuration exists yet; it comes with
  [ADR-0024](0024-one-host-in-germany-until-a-trigger-says-otherwise.md).
  [deployment-topology.md](../../operations/deployment-topology.md) records that production sets
  `PREPEET_PROFILE=practice`.

## Alternatives considered

**Rely on no employer tenant existing.** Rejected: true today, but nothing enforces it, and an
accidental tenant would expose screening paths with none of their obligations met.

**Remove or branch off the screening code.** Rejected: code that is not built and tested rots, and the
switch back would become a project.

**One flag per feature.** Rejected: dozens of flags drift out of agreement; one profile names a
coherent state of the whole product.

## Consequences

- Positive: production obligations match what production actually does.
- Positive: the switch to screening is a reviewed configuration change, with its conditions written
  down in advance.
- Negative: one more configuration value, and tests must run the router under both profiles.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| An endpoint serving employers is tagged wrongly and stays reachable | A test enumerates every operation and fails on any untagged one; a second test runs the `practice` router against every recruiting and tenant operation |
| The web app shows a dead link | The navigation reads the same capability response the router honours, tested under both profiles |
| `screening` is set in production before its conditions are met | The value is set only in the production deploy configuration, which changes through a reviewed commit that links this ADR |

## Reversibility and migration

Trivial. Changing the profile is a deploy. No data migration.

## Validation

- Under `practice`, every `recruiting` and `tenant` operation answers 404, proven by test.
- A screen-mode session cannot be created or started under `practice`.
- The full suite passes under both profiles in CI.
