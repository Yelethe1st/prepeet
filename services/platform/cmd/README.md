# cmd — entry points and the composition root

## What this owns

Five binaries, and the one package they share.

| Directory | What it is |
|---|---|
| `api` | Serves the browser and the voice agent over HTTP |
| `worker` | Runs the Temporal workflows and activities, and the outbox routes that start them |
| `migrate` | Applies the database migrations in `platform/database/sql` |
| `opsctl` | The operator's command line: the backlog, quotas, privacy requests, study enrolment |
| `contentctl` | Publishes git-authored content into the artifact registry (ADR-0011) |
| `wiring` | Adapters more than one binary composes, so they are written once |

`cmd` is the only place allowed to see more than one bounded context (ADR-0005). A context declares
the interface it needs in its own words; the adapter that satisfies it with another context's types
lives here, because nowhere else may import both. That is why `cmd/api` is large: it is the
architecture made visible, one adapter per port.

## What this must never do

An adapter translates and composes. It does not decide. A rule about the product, such as how long a
pause may run or what a session is grounded in, belongs to the context that owns the concept, where
it is tested against the coverage floor and any binary can reach it. An adapter that has started to
decide is a rule nobody reviews as one.

An adapter two binaries need goes in `wiring` rather than being copied into each `main`. Two copies
of a translation are two places for it to drift.
