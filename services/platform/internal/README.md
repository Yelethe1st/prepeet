# internal — bounded contexts

## What this owns

One package per bounded context from the domain model: billing, candidate, catalog, content,
evaluation, identity, interview, notification, operations, privacy, progression, recruiting and
tenantadmin. Each is a single Go package holding its rules, its store where it has one, and the narrow
interfaces it needs from elsewhere; a store's sqlc-generated queries sit in a `db` subpackage beside
it, which nothing edits by hand. A context is
split into further packages only when one part is used without the rest, never to draw layers.

`api` is the HTTP transport for all of them, built on the server generated from the OpenAPI contract.
It declares a port per context and knows none of them.

## What this must never do

A context never imports another context, and never reads or writes tables it does not own.
Cross-context work goes through an interface the consumer declares and `cmd` wires, or through an
event. `internal/architecture` enforces this on every build (ADR-0005).

A context never imports `platform/httpserver`. Only `api` is the transport; the worker and the
operator console call the same contexts with no HTTP request in sight.

## The directories here that are not contexts

`architecture` holds the tests that enforce the rules above. It contains no production code.

`isolation` is SEC-02's adversarial tenant-isolation suite. It holds no production code and never
will: only tests, which attack one request path through the HTTP handler, the bounded context and the
database at once. That is why it is allowed to import more than one context, and the exemption is
declared in `architecture/architecture_test.go`, conditional on the package staying free of
production code.
