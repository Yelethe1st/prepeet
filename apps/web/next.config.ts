import path from "node:path";
import type { NextConfig } from "next";

/**
 * Next.js configuration.
 *
 * `reactStrictMode` stays on because the realtime surfaces in RTC-06 depend on
 * effects being cleanly torn down, and strict mode surfaces a missing cleanup
 * during development rather than as a stuck microphone in production.
 */
const nextConfig: NextConfig = {
  reactStrictMode: true,
  poweredByHeader: false,

  /**
   * The production image ships the standalone server rather than node_modules.
   * Next traces exactly which files the server touches and copies only those,
   * so the image carries no dev dependencies and no package manager.
   *
   * The tracing root is the repository root because the app imports the
   * generated contracts from packages/generated, outside apps/web. Rooted at
   * the app, the trace would stop at that boundary and Next would guess the
   * root from whichever lockfile it found first.
   */
  output: "standalone",
  outputFileTracingRoot: path.join(__dirname, "../.."),

  /**
   * The API is reached on the same origin as the page, and this is what makes
   * that true while developing.
   *
   * The contract declares its server as `/api/v1`, a path rather than an
   * absolute URL, which is a statement that the browser and the API share an
   * origin. In a deployed environment the load balancer arranges that. Locally
   * the two are separate processes on separate ports, so without this rewrite
   * the browser would ask Next for `/api/v1/auth/login` and get a 404.
   *
   * Same-origin rather than pointing the client at http://localhost:8080 for
   * two reasons beyond matching the contract. It needs no CORS configuration,
   * so the local arrangement does not differ from the deployed one in a way
   * that hides a missing header until staging. And the session cookie is
   * SameSite=Lax: it would survive this particular cross-origin case, since
   * ports do not make two URLs cross-site, but relying on that means the first
   * time the API moves to its own hostname the cookies stop being sent and
   * nothing explains why.
   *
   * Development only (ADR-0031). In production Caddy sends /api to Go before
   * a request reaches Next, and the web container cannot reach the API at
   * all, so a production rewrite could only ever be a confusing failure. A
   * production build has none, which also keeps the Next server from being
   * a proxy anyone could come to rely on.
   */
  async rewrites() {
    if (process.env.NODE_ENV !== "development") return [];
    const api = process.env.PREPEET_API_ORIGIN ?? "http://localhost:8080";
    return [{ source: "/api/:path*", destination: `${api}/api/:path*` }];
  },

  /**
   * Headers on every page (ADR-0031). Go sets its own on API responses; these
   * are for the HTML and its assets, which until now carried none.
   *
   * - Framing is refused outright, by both the modern and the old header: no
   *   page here is meant to be embedded, and the prepare and session screens
   *   ask for the microphone, which is exactly what clickjacking targets.
   * - The CSP is deliberately partial. `base-uri` and `object-src` close two
   *   injection routes at no cost. A `script-src` is left out: Next's inline
   *   bootstrap needs either `'unsafe-inline'`, which protects little, or
   *   per-request nonces, which need a Proxy this ADR forbids. The full
   *   policy is recorded as owed in the ADR rather than half-done here.
   * - Referrers stay on this origin, because paths carry session and campaign
   *   ids, and a link out would otherwise hand them to whoever it points at.
   * - Only this origin may ask for the microphone, and nothing may ask for the
   *   camera, location or payment: the product uses none of them, and an
   *   injected script that tried would be refused by the browser.
   * - HSTS is Caddy's, not this server's: it is about the whole name,
   *   including /api, and over plain HTTP in development it means nothing.
   */
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Frame-Options", value: "DENY" },
          {
            key: "Content-Security-Policy",
            value: "frame-ancestors 'none'; base-uri 'self'; object-src 'none'",
          },
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "Referrer-Policy", value: "same-origin" },
          {
            key: "Permissions-Policy",
            value: "microphone=(self), camera=(), geolocation=(), payment=()",
          },
        ],
      },
    ];
  },
};

export default nextConfig;
