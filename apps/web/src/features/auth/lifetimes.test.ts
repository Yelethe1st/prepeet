import { describe, expect, it } from "vitest";

import {
  LIFETIME_MINUTES,
  RESEND_COOLDOWN_SECONDS,
  lifetimePhrase,
} from "./lifetimes";

/**
 * How long an emailed proof lives, and the one thing that must stay true
 * about it: the screen agrees with the email and with the server.
 *
 * This was not hypothetical. The registration banner said the verification
 * link expired in an hour and the expired screen explained that "an hour-old
 * link is a much smaller problem than a permanent one", while the server issued
 * a thirty-minute token and the email it sent said thirty minutes. Somebody who
 * read the screen rather than the email had every reason to think a click at
 * forty minutes was well inside the window, and the screen they then got told
 * them the link had expired.
 *
 * A number in prose cannot be checked by a type, so it is checked here instead.
 */

/** The Go constant each kind mirrors, from internal/identity/flows.go. */
const declaredAs = {
  verify_email: "verifyTTL",
  password_reset: "resetTTL",
  magic_link: "magicTTL",
  otp: "otpTTL",
} as const;

async function flowsSource(): Promise<string> {
  const { readFileSync } = await import("node:fs");
  const { resolve } = await import("node:path");

  return readFileSync(
    resolve(
      process.cwd(),
      "../../services/platform/internal/identity/flows.go",
    ),
    "utf8",
  );
}

describe("the lifetime of an emailed proof", () => {
  it("matches the server for every kind", async () => {
    const source = await flowsSource();

    for (const [kind, constant] of Object.entries(declaredAs)) {
      const declared = new RegExp(
        `${constant}\\s*=\\s*(\\d+)\\s*\\*\\s*time\\.Minute`,
      ).exec(source);

      expect(
        declared,
        `${constant} was not found in the identity package`,
      ).not.toBeNull();
      expect(
        Number(declared?.[1]),
        `the browser tells people ${LIFETIME_MINUTES[kind as keyof typeof declaredAs]} minutes for ${kind}`,
      ).toBe(LIFETIME_MINUTES[kind as keyof typeof declaredAs]);
    }
  });

  it("covers every kind the server issues, so a new one cannot be missed", async () => {
    // Without this, adding a fifth TTL to flows.go would leave a screen with no
    // number rather than with a wrong one, and nothing would say so.
    const source = await flowsSource();
    const found = [
      ...source.matchAll(/(\w+TTL)\s*=\s*\d+\s*\*\s*time\.Minute/g),
    ]
      .map((match) => match[1])
      .sort();

    expect(found).toEqual(Object.values(declaredAs).slice().sort());
  });

  it("says the window in words a screen can use", () => {
    expect(lifetimePhrase("verify_email")).toBe("30 minutes");
    expect(lifetimePhrase("otp")).toBe("10 minutes");
  });
});

describe("the wait between two emails of the same kind", () => {
  it("matches the window the server counts in", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");

    const main = readFileSync(
      resolve(process.cwd(), "../../services/platform/cmd/api/main.go"),
      "utf8",
    );

    const declared =
      /Resend:\s*ratelimit\.NewPostgres\([^)]*Window:\s*([^,}]+)/.exec(main);

    expect(
      declared,
      "the Resend counter was not found in cmd/api",
    ).not.toBeNull();
    // Written as a Go duration expression rather than a number, so the
    // assertion names the one this constant was derived from. A change to
    // 30 * time.Second fails here rather than silently making every screen
    // wait twice as long as the server does.
    expect(declared?.[1]?.trim()).toBe("time.Minute");
    expect(RESEND_COOLDOWN_SECONDS).toBe(60);
  });
});
