# ADR-0028: The caller is resolved once per request, from the contract, and handlers are grouped by resource

**Status:** Accepted  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** None  
**Superseded by:** None

## Context

The audit found the session lookup (`sessionTokenFromContext` followed by `identity.Lookup`) written
out 64 times in `internal/api`, plus ten `caller` helpers in two different shapes (`campaigns.go`,
`equivalence.go`, `evidence_bank.go`, `improvement_consents.go`, `invitations.go`,
`personal_requirements.go`, `plans.go`, `roster.go` and others). It also found
`cmd/api/interview_adapter.go` at 3,385 lines and `internal/api/interviews.go` at 2,391, holding most
of the practice and screening interview surface.

Repeated authentication code is a security problem, not only a tidiness one: a handler that forgets
the lookup, or does it in the wrong order, is an authorization bug, and with 64 copies nothing makes
forgetting visible.

The server already runs strict middleware (`carryCredentials` in `server.go`), and the OpenAPI document
already declares which security scheme each operation needs (`sessionCookie` or `serviceToken`).

Remediation tasks T-07, T-08 and T-09 plan the mechanical part. This ADR records the rule they
implement, so it holds after the refactor.

## Decision

What already existed when this was implemented: every operation declares `x-prepeet-capability`
(`public`, `authenticated`, `service`, or a capability name), and the server refuses to start if one
does not. T-07 put the session lookup behind three helpers (`signedIn`, `authorize`, `authorizeIn` in
`caller.go`). What was missing was anything that made a handler call them.

1. **`requireCaller` (`internal/api/principal.go`) refuses every operation at its declared level before
   the handler runs.** `public` passes with no lookup. `service` needs the deployment's service token,
   compared in constant time, and never accepts a person's session. `authenticated` and capability
   operations need a session the identity service accepts; it is looked up once and put in the request
   context. An operation with no declaration is refused. Each refusal is the response handlers already
   gave, so the check moved without changing what anyone is told.
2. **`signedIn` answers the resolved principal** without a second lookup.
3. **Capability checks stay in the handlers**, because which capability applies can depend on the
   campaign or session being touched. `authorize` and `authorizeIn` still look the session up inside
   `identity.Authorize`: one extra indexed read on capability operations, accepted for the guarantee.
   An identity method that authorizes an already-resolved principal would remove it later.
4. **The contract's two declarations must agree.** `contract_security_internal_test.go` fails when an
   operation's OpenAPI `security` and its `x-prepeet-capability` say different things, including an
   anonymous alternative on an operation that needs a session.
5. **Files stay under 1,000 lines**, enforced by
   [ADR-0027](0027-go-static-analysis-and-a-size-ratchet.md)'s ratchet. T-08 and T-09 split the two
   large interview files.

The service-token comparison inside each internal handler is now redundant and stays for the moment as
defence in depth; removing it is a follow-up, not part of this decision.

## Alternatives considered

**A shared `caller` helper each handler still calls (T-07's minimum).** Removes the duplication but not
the failure mode: a handler can still forget to call it. Accepted as an intermediate step only.

**Authorization entirely in middleware.** Rejected: capability checks depend on the specific campaign,
session or plan being touched, which only the handler knows.

## Consequences

- Positive: authentication is in one place, and an unprotected endpoint fails a test.
- Positive: the two largest files stop being where most interview changes collide.
- Negative: a large mechanical diff. It lands as moves first, behaviour second, so review can tell them
  apart.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| The refactor changes behaviour | The per-code auth tests in `internal/api` run unchanged before and after; moves land in commits of their own |
| An internal operation is accidentally opened to sessions | The operation-enumeration test checks each operation's scheme, not only that one exists |

## Reversibility and migration

Code-only, no data or contract change.

## Validation

- Outside the middleware, `identity.Lookup` in `internal/api` is called only as a fallback for a
  caller the middleware did not resolve (`signedIn`, the read audit) and by `GetCurrentUser`, which
  acts on the session itself.
- The operation-enumeration test passes and fails when an operation's security is removed.
- No file in `internal/api` or `cmd/api` exceeds 1,000 lines.
