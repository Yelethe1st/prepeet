import { describe, expect, it } from "vitest";

import {
  MAXIMUM_NAME_LENGTH,
  MINIMUM_PASSWORD_LENGTH,
  forgotPasswordSchema,
  otpSchema,
  registerSchema,
  resetPasswordSchema,
  signInSchema,
} from "./schemas";

/**
 * Client-side validation, and what it is deliberately not.
 *
 * The server is the authority. These checks exist so that an obvious mistake is
 * caught without a round trip, and every one of them is the weakest rule that
 * catches a genuine error: anything stricter is a second definition of what is
 * valid, and the one that drifts tells somebody their input is fine when it is
 * not.
 */

describe("signing in", () => {
  it("accepts a plausible address and any password", () => {
    const result = signInSchema.safeParse({
      email: "daniel.okonkwo@example.com",
      password: "x",
    });

    expect(result.success).toBe(true);
  });

  /**
   * No length rule on sign-in, and this is the assertion that keeps it that
   * way. An existing password that no longer meets a current rule must still be
   * usable to sign in, or raising the minimum locks people out of their own
   * accounts.
   */
  it("does not impose a length rule on an existing password", () => {
    const result = signInSchema.safeParse({
      email: "a@b.co",
      password: "short",
    });

    expect(result.success).toBe(true);
  });

  it("catches a missing address before a round trip", () => {
    const result = signInSchema.safeParse({ email: "", password: "x" });

    expect(result.success).toBe(false);
  });

  it("catches something that is not an address", () => {
    const result = signInSchema.safeParse({
      email: "not-an-address",
      password: "x",
    });

    expect(result.success).toBe(false);
  });
});

describe("registering", () => {
  it("accepts a candidate with a long enough password", () => {
    const result = registerSchema.safeParse({
      email: "daniel.okonkwo@example.com",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "a-long-enough-password",
      accountType: "candidate",
    });

    expect(result.success).toBe(true);
  });

  it("refuses a password shorter than the server accepts", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "x".repeat(MINIMUM_PASSWORD_LENGTH - 1),
      confirm: "x".repeat(MINIMUM_PASSWORD_LENGTH - 1),
      accountType: "candidate",
    });

    expect(result.success).toBe(false);
  });

  it("accepts one exactly at the minimum, so the boundary is not off by one", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "x".repeat(MINIMUM_PASSWORD_LENGTH),
      confirm: "x".repeat(MINIMUM_PASSWORD_LENGTH),
      accountType: "candidate",
    });

    expect(result.success).toBe(true);
  });

  it("does not ask a candidate for an organisation name", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "a-long-enough-password",
      accountType: "candidate",
      organisationName: "",
    });

    expect(result.success).toBe(true);
  });

  it("requires one from an organisation", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "a-long-enough-password",
      accountType: "organisation",
      organisationName: "",
    });

    expect(result.success).toBe(false);
  });

  /**
   * Reported against the field rather than the form, so it appears next to the
   * input rather than at the top where somebody has to work out which control
   * it means.
   */
  it("reports a missing organisation name against that field", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "a-long-enough-password",
      accountType: "organisation",
      organisationName: "   ",
    });

    expect(result.success).toBe(false);
    if (!result.success) {
      expect(result.error.issues[0]?.path).toEqual(["organisationName"]);
    }
  });

  it("refuses an account type the contract does not define", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "a-long-enough-password",
      accountType: "administrator",
    });

    expect(result.success).toBe(false);
  });
  /**
   * The confirmation, DEC-26. The prototype asks once and offers a reveal;
   * registration is the one password entry with no recovery path behind it, so
   * it asks twice as well. The rule lives beside the length rule rather than in
   * the component, because a form that agreed with itself and disagreed with
   * the schema is exactly the drift this file exists to prevent.
   */
  it("refuses two passwords that are not the same", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "a-long-enough-passwort",
      accountType: "candidate",
    });

    expect(result.success).toBe(false);
  });

  it("reports a mismatch against the confirmation rather than the password", () => {
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      confirm: "something-else-entirely",
      accountType: "candidate",
    });

    expect(result.success).toBe(false);
    if (!result.success) {
      expect(result.error.issues[0]?.path).toEqual(["confirm"]);
    }
  });

  it("refuses a missing confirmation rather than treating it as agreement", () => {
    // An absent field and an empty one are both somebody who did not confirm.
    // A rule that only compared what was present would pass the first.
    const result = registerSchema.safeParse({
      email: "a@b.co",
      firstName: "Daniel",
      lastName: "Okonkwo",
      password: "a-long-enough-password",
      accountType: "candidate",
    });

    expect(result.success).toBe(false);
  });
});

/**
 * The one number repeated from the server.
 *
 * The contract expresses the minimum as a schema constraint that does not
 * survive into the generated TypeScript, so it is written twice. This is what
 * stops the two drifting, and it fails naming both values rather than leaving
 * somebody to find the other one.
 */
describe("the password minimum", () => {
  it("matches the server's", async () => {
    const { readFileSync } = await import("node:fs");
    const { resolve } = await import("node:path");

    const identity = readFileSync(
      resolve(
        process.cwd(),
        "../../services/platform/internal/identity/identity.go",
      ),
      "utf8",
    );

    const declared = /minPasswordLength\s*=\s*(\d+)/.exec(identity);

    expect(
      declared,
      "minPasswordLength was not found in the identity package",
    ).not.toBeNull();
    expect(
      Number(declared?.[1]),
      `the browser requires ${MINIMUM_PASSWORD_LENGTH}`,
    ).toBe(MINIMUM_PASSWORD_LENGTH);
  });
});

describe("forgotPasswordSchema", () => {
  it("normalises the address the way the server will", () => {
    const parsed = forgotPasswordSchema.parse({
      email: "  Amara.Eze@Example.COM ",
    });
    expect(parsed.email).toBe("amara.eze@example.com");
  });

  it("refuses a non-address", () => {
    expect(
      forgotPasswordSchema.safeParse({ email: "not-an-address" }).success,
    ).toBe(false);
  });
});

describe("resetPasswordSchema", () => {
  it("holds the new password to the same floor as registration", () => {
    const short = resetPasswordSchema.safeParse({
      password: "eleven chars",
      confirm: "eleven chars",
    });
    // "eleven chars" is 12 characters, which is exactly the floor.
    expect(short.success).toBe(true);

    const tooShort = resetPasswordSchema.safeParse({
      password: "elevenchars",
      confirm: "elevenchars",
    });
    expect(tooShort.success).toBe(false);
  });

  it("reports a mismatch against the confirmation field", () => {
    const parsed = resetPasswordSchema.safeParse({
      password: "a long enough password",
      confirm: "a different long password",
    });
    expect(parsed.success).toBe(false);
    if (!parsed.success) {
      expect(parsed.error.issues[0]?.path).toEqual(["confirm"]);
    }
  });
});

describe("otpSchema", () => {
  it("accepts exactly six digits", () => {
    expect(otpSchema.safeParse({ code: "123456" }).success).toBe(true);
  });

  it.each(["12345", "1234567", "12345a", ""])("refuses %j", (code) => {
    expect(otpSchema.safeParse({ code }).success).toBe(false);
  });
});

/**
 * The name is asked for at registration because that is the one moment
 * somebody is present to be asked. An account that starts without one greets
 * its holder by their email address until they think to change it.
 */
describe("the name a registration asks for", () => {
  const valid = {
    email: "ada@example.com",
    firstName: "Ada",
    lastName: "Okafor",
    password: "a-long-enough-password",
    confirm: "a-long-enough-password",
    accountType: "candidate" as const,
  };

  it("accepts an ordinary name", () => {
    expect(registerSchema.safeParse(valid).success).toBe(true);
  });

  it("asks for a first name that was left blank", () => {
    const result = registerSchema.safeParse({ ...valid, firstName: "   " });

    expect(result.success).toBe(false);
    expect(JSON.stringify(result)).toMatch(/enter your first name/i);
  });

  /**
   * Length, and nothing else. Every pattern anybody writes for a name refuses
   * somebody's real one, so the only rule is the one the server also holds.
   */
  it("accepts a name a stricter rule would refuse", () => {
    const result = registerSchema.safeParse({
      ...valid,
      firstName: "Ana Maria",
      lastName: "van der Berg-O'Neill",
    });

    expect(result.success).toBe(true);
  });

  it("refuses one longer than the server would store", () => {
    const result = registerSchema.safeParse({
      ...valid,
      lastName: "a".repeat(MAXIMUM_NAME_LENGTH + 1),
    });

    expect(result.success).toBe(false);
  });
});
