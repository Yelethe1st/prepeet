import { afterEach, describe, expect, it, vi } from "vitest";

import nextConfig from "../next.config";

/**
 * ADR-0031: what the Next server says about every page, and what it does not
 * do in production.
 */

afterEach(() => {
  vi.unstubAllEnvs();
});

async function pageHeaders(): Promise<Record<string, string>> {
  const rules = (await nextConfig.headers?.()) ?? [];
  const everyPage = rules.find((rule) => rule.source === "/:path*");
  expect(everyPage, "a rule covering every path").toBeDefined();
  return Object.fromEntries(
    (everyPage?.headers ?? []).map(({ key, value }) => [
      key.toLowerCase(),
      value,
    ]),
  );
}

describe("ADR-0031: page headers", () => {
  it("refuses to be framed, by any site including its own", async () => {
    const headers = await pageHeaders();
    expect(headers["x-frame-options"]).toBe("DENY");
    expect(headers["content-security-policy"]).toContain(
      "frame-ancestors 'none'",
    );
  });

  it("closes the two injection routes a page gets for free", async () => {
    const csp = (await pageHeaders())["content-security-policy"];
    expect(csp).toContain("base-uri 'self'");
    expect(csp).toContain("object-src 'none'");
  });

  it("does not let a browser guess a content type", async () => {
    expect((await pageHeaders())["x-content-type-options"]).toBe("nosniff");
  });

  it("keeps session ids in paths from leaving the origin as a referrer", async () => {
    expect((await pageHeaders())["referrer-policy"]).toBe("same-origin");
  });

  it("lets this origin ask for the microphone and nothing else", async () => {
    const policy = (await pageHeaders())["permissions-policy"];
    expect(policy).toContain("microphone=(self)");
    expect(policy).toContain("camera=()");
    expect(policy).toContain("geolocation=()");
    expect(policy).toContain("payment=()");
  });

  it("leaves transport security to the edge, which is the only place it means anything", async () => {
    expect((await pageHeaders())["strict-transport-security"]).toBeUndefined();
  });
});

describe("ADR-0031: the production server proxies nothing", () => {
  it("rewrites /api to the local API while developing", async () => {
    vi.stubEnv("NODE_ENV", "development");
    vi.stubEnv("PREPEET_API_ORIGIN", "http://localhost:9999");
    expect(await nextConfig.rewrites?.()).toEqual([
      {
        source: "/api/:path*",
        destination: "http://localhost:9999/api/:path*",
      },
    ]);
  });

  it("defaults to the API's local port", async () => {
    vi.stubEnv("NODE_ENV", "development");
    vi.stubEnv("PREPEET_API_ORIGIN", undefined);
    expect(await nextConfig.rewrites?.()).toEqual([
      {
        source: "/api/:path*",
        destination: "http://localhost:8080/api/:path*",
      },
    ]);
  });

  it("has no rewrite in a production build", async () => {
    vi.stubEnv("NODE_ENV", "production");
    expect(await nextConfig.rewrites?.()).toEqual([]);
  });
});
