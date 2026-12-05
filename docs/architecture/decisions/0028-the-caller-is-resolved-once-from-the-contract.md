# ADR-0028: The caller is resolved once per request, from the contract, and handlers are grouped by resource

**Status:** Proposed  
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

1. **One strict middleware resolves the principal** for every operation whose contract requires
   `sessionCookie`, before any handler runs, and puts it in the request context. An operation that
   requires a session and has none, or an invalid one, is refused there with the existing
   unauthenticated response. Operations requiring `serviceToken` are resolved the same way into a
   service principal.
2. **Handlers read the principal with one accessor**, `principalFrom(ctx)`, and never call
   `identity.Lookup` themselves. Capability checks stay in the handler, because they depend on the
   resource being touched.
3. **The contract decides.** Which operations need which principal comes from the security
   requirements in `openapi.yaml`, so a new endpoint is protected by declaring it, not by remembering a
   call. A test enumerates every operation and fails if one has no security requirement and is not on
   the explicit public list (health, sign-in and similar).
4. **Files are grouped by resource**, no file over 1,000 lines (enforced by
   [ADR-0027](0027-go-static-analysis-and-a-size-ratchet.md)'s ratchet). The interview surface splits
   along the lines the controller already uses: session lifecycle, timeline events, proposals and
   directives, controller context, media, and screening.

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

- `rg "identity.Lookup" services/platform/internal/api` finds only the middleware.
- The operation-enumeration test passes and fails when an operation's security is removed.
- No file in `internal/api` or `cmd/api` exceeds 1,000 lines.
