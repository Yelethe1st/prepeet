# ADR-0031: The Next.js server presents and holds nothing

**Status:** Accepted  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-09  
**Review date:** 2027-06-09  
**Supersedes:** None  
**Superseded by:** None

Settles item 12 of the required initial ADRs, "Next.js deployment and strict Go backend boundary".
Amends one row of the [architecture brief](../architecture-and-implementation-brief.md)'s rendering
table, and builds on [ADR-0024](0024-one-host-in-germany-until-a-trigger-says-otherwise.md), which
already puts the web in a container behind Caddy.

## Context

The brief says Go is the authoritative backend and that Next.js Route Handlers or Server Actions
"may support presentation/session mechanics but may not duplicate domain logic or direct database
access". It also lists "Authenticated shell/initial read: Server Component calling Go" as the
default for authenticated pages. Neither line was ever turned into a rule a build could check, and
the second was never built.

What the web actually is, checked on 2026-12-09:

- No Route Handlers, no Server Actions, and no Proxy (`middleware.ts` in earlier Next versions).
- No Server Component calls Go. The one request-time read on the server is the root layout reading
  the theme cookie, so the first paint is in the right theme.
- Every read and write goes from the browser to `/api/v1` on the page's own origin, through the
  generated client and TanStack Query. In production Caddy routes `/api/*` to Go before a request
  reaches Next. In development a Next rewrite does the same job.
- The only environment variables the source reads are `NEXT_PUBLIC_*`, baked in at build time. The
  web container has no environment file and holds no secret.
- It runs as Next's standalone server in its own image (ADR-0024).

That shape is good, and nothing holds it in place. Each thing that would break it is one ordinary
file away:

- A `route.ts` is a second API, with its own authentication and its own idea of a session.
- A `"use server"` function is an RPC endpoint that Next creates without a contract, and Go's
  Origin and CSRF checks never see it.
- A `proxy.ts` runs on every request, and it is where authorisation decisions start leaking out of
  Go.

Two gaps were also found on the way:

- **The network.** In production, the web container shared the default network with PostgreSQL,
  Temporal and the API. A careless server-side fetch would simply have worked.
- **Headers.** The HTML pages carried no security headers at all. The API sets its own, the edge
  set none, and the pages that ask for the microphone could be framed by any site.

## Decision

1. **Next runs as its standalone Node server, one container, behind Caddy, on the ADR-0024 host.**
   It renders pages and serves their assets.
2. **The Next server holds nothing and calls nothing.**
   - No Route Handlers, Server Actions or Proxy.
   - No server-only environment variables; the source reads `NEXT_PUBLIC_*` alone.
   - No client library for the database, Temporal, S3, LiveKit's server API or a model provider.
   - No Server Component calls Go. Request-time reads on the server are limited to the request's
     own presentation cookies, which today means the theme.
   - Every read and write goes from the browser to Go on the same origin.
3. **The authenticated initial read is a Client Component, not a Server Component calling Go.**
   This amends the brief's rendering table. Forwarding the person's cookie from the Next server
   to Go would make the web container a carrier of session credentials, and it would need the
   network route that decision 4 removes. It would buy a faster first paint that nobody has
   measured a need for. Revisit when public pages need data at render time for search engines, or
   when a measured first load on a real connection says the client round trip costs too much.
4. **The network enforces decision 2 in production.**
   - The web container is on one network, `edge`, which it shares with Caddy alone.
   - The network is `internal`, so it has no gateway. The web cannot reach the API, the database or
     the internet.
   - It needs none of them: fonts are fetched at build time, Next telemetry is off, and no page
     loads a remote image.
5. **The production Next server proxies nothing.** The `/api` rewrite exists only under
   `next dev`. A production build has none, so nobody can come to rely on Next as a proxy, and a
   misrouted request fails plainly.
6. **Pages carry security headers, set by Next so that development and production send the same
   ones:**
   - `X-Frame-Options: DENY`, and a CSP of `frame-ancestors 'none'; base-uri 'self'; object-src
     'none'`;
   - `X-Content-Type-Options: nosniff`;
   - `Referrer-Policy: same-origin`, because paths carry session and campaign ids;
   - `Permissions-Policy: microphone=(self), camera=(), geolocation=(), payment=()`.

   HSTS is set once by Caddy for the whole name, pages and `/api` alike, for a year, with no
   `includeSubDomains` and no `preload`. Both of those are hard to take back.

## Implementation notes

- Decision 2 is checked by `apps/web/src/server-boundary.test.ts`. It parses the source, rather
  than grepping it, so a string that merely contains `use server` is not mistaken for a directive.
- Decisions 5 and 6 are checked by `apps/web/src/next-config.test.ts`.
- Decision 4 and HSTS are checked by `tools/singlehost/boundary_test.go`, which runs in
  `make check-single-host`.
- The network was also tried with a throwaway stack shaped like production: Caddy on `default` and
  `edge`, the web on `edge` alone, and the API on `default`. Caddy served the web. From inside the
  web container, neither `api` nor `example.com` resolved.
- The browser tests run a production build and stub `/api` in the browser, so they never relied on
  the rewrite.

## Alternatives considered

- **A static export served by Caddy, with no Node server at all.** This is the smallest possible
  surface, and it was rejected for two reasons:
  - The dynamic routes (`/session/[id]`, `/campaigns/[id]`, the OAuth callback) name ids that are
    not known at build time.
  - The theme is read from a cookie at render, so the first paint is right. An export would need an
    inline script for that, and it would flash otherwise.

  Revisit if the server keeps doing nothing a static file could not.
- **A managed Next host (Vercel or similar).** Rejected. It adds a second vendor and sub-processor
  that sees every page request, outside the single jurisdiction ADR-0024 chose. It also buys
  features this decision forbids.
- **Allow Server Components to call Go, forwarding the cookie.** This is the brief's original row.
  Rejected for now, for the reasons in decision 3, and with a stated trigger to revisit.
- **Route Handlers as a backend-for-frontend.** Rejected. That is a second API surface with its own
  sessions, which the brief already says may not duplicate domain logic, and nothing here needs
  one.
- **A full Content Security Policy now.** Deferred rather than rejected; see Risks. Without nonces,
  a `script-src` needs `'unsafe-inline'` for Next's bootstrap, which protects little. Nonces need a
  Proxy, which decision 2 forbids. The options are Next's experimental hash-based SRI, or an
  amendment that allows a Proxy for nonces alone.

## Consequences

- A whole class of mistakes fails a unit test rather than a review: a second API, an unaudited
  RPC, or a secret in the web container. In production the same mistakes would also fail at
  runtime.
- The web container is the least trusted thing on the host and is treated that way. A compromise
  of it reaches Caddy and nothing else.
- Authenticated pages render their shell and then fetch. This was already true, and it is now a
  decision rather than an accident.
- Pages can no longer be framed, and cannot ask for the camera or location. Session ids no longer
  leave in a `Referer`.

## Risks and mitigations

- **No script CSP yet.** An injected script would run. This is mitigated by React's escaping, the
  absence of `dangerouslySetInnerHTML` on user content, and `base-uri` and `object-src`. A full CSP
  is owed before screening opens to third parties' candidates. Start it in report-only mode, so a
  wrong policy is seen in reports rather than as a broken session screen.

  On 2026-12-09 the owner set the timing: the script CSP waits until screening work starts, and is
  its own ADR then. What that ADR starts from, checked the same day against a production build:
  - Next's experimental build-time hashing (`experimental.sri`) does not get there. A built page
    carries 6 to 37 inline scripts holding that page's own data, and every page is rendered per
    request because the root layout reads the theme cookie. Those scripts cannot be hashed at
    build time; the hashing covers only the external chunks.
  - So a strict `script-src` means a per-request nonce. Next issues one only from a Proxy, which
    decision 2 forbids. The ADR will have to amend decision 2 to allow a Proxy that issues the
    nonce and does nothing else.
  - Check whether the audio path loads worklets or workers from `blob:` URLs, which `script-src`
    would also govern.
- **A future need for server-side data.** Decision 3 names the triggers. Meeting one means
  amending this ADR to add a route from `edge` to the API alone, not quietly joining `default`.
- **The boundary test's lists are not exhaustive.** A backend client it does not name would get
  past the dependency rule. The network still refuses the connection at runtime, which is why both
  halves exist.

## Reversibility and migration

Cheap. Each decision is configuration or a test: the `networks` lines in the compose file, the
headers and the rewrite condition in `next.config.ts`, and the HSTS line in the Caddyfile. No data
or contract migration. HSTS is the one part that outlives a revert: browsers that saw it keep
insisting on HTTPS for a year, which is why it is set without `includeSubDomains` or `preload`.

## Validation

- `pnpm test` (the boundary and config tests) and `make check-single-host` pass on every change.
- After the first deploy to the real host: `curl -sI https://<domain>/` shows the page headers and
  HSTS. `docker compose exec web wget -T 3 http://api:8080/healthz` fails to resolve.
