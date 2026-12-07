# tools — developer tooling

## What this owns

Contract checking, code generation, build gates, dependency auditing, seeding, load testing, prompt
evaluation and data migration utilities.

A gate that lives here is invoked through a make target rather than copied into a CI step, so the
pipeline and an engineer run the same check. `coverage/` holds the coverage floor and the filter that
excludes generated packages from it, `docs/links.sh` checks internal documentation links, `vulncheck/` turns a govulncheck report into a pass or a failure (and, under ADR-0026, refuses a deploy
on a stale toolchain and moves the toolchain and its build image together),
and `golimits/` is the Go size ratchet from ADR-0027: limits for new code, a reasoned exception for
each function that was already over one, and the errcheck exclusions `make lint-go` uses.

## What this must never do

A tool never becomes a runtime dependency of a deployable.
