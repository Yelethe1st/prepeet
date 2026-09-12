import { beforeEach, describe, expect, it } from "vitest";

import {
  forgetSentEmail,
  maskEmail,
  readSentEmail,
  rememberSentEmail,
} from "./sentEmail";

describe("sentEmail storage", () => {
  beforeEach(() => sessionStorage.clear());

  it("round-trips what was sent", () => {
    rememberSentEmail({
      kind: "password_reset",
      email: "amara.eze@example.com",
    });
    expect(readSentEmail()).toMatchObject({
      kind: "password_reset",
      email: "amara.eze@example.com",
    });
  });

  it("returns null for an empty tab", () => {
    expect(readSentEmail()).toBeNull();
  });

  it("returns null rather than a broken object for corrupt storage", () => {
    sessionStorage.setItem("prepeet.sent-email", "{not json");
    expect(readSentEmail()).toBeNull();

    sessionStorage.setItem("prepeet.sent-email", JSON.stringify({ email: 7 }));
    expect(readSentEmail()).toBeNull();
  });
});

describe("maskEmail", () => {
  it("keeps the first and last letter and the domain", () => {
    // The prototype's shape: recognisable to its owner, useless to a shoulder.
    expect(maskEmail("daniel.okonkwo@example.com")).toBe(
      "d•••••••••o@example.com",
    );
  });

  it("does not reveal a short local part by masking nothing", () => {
    expect(maskEmail("ab@example.com")).toBe("a•@example.com");
  });

  it("leaves something unaddress-like alone rather than corrupting it", () => {
    expect(maskEmail("not-an-address")).toBe("not-an-address");
  });
});

/**
 * When the send happened, and why anything needs to know.
 *
 * The one-time-code screen resumes from this store: request a code, and a
 * later visit to /otp skips the address and shows the boxes. That is right
 * while the code is alive, because asking again would issue a new code and
 * kill the one already in somebody's inbox.
 *
 * It was wrong afterwards. The value survived for the whole tab session, so
 * following "Sign in with a one-time code" an hour later went straight to six
 * empty boxes above the sentence "We emailed a six-digit code to r…p@example
 * .test. It is valid for 10 minutes." No code had been sent, the one it meant
 * had expired fifty minutes earlier, and the screen offered no way to say so.
 *
 * The fact that an email was sent does not expire, so this stores the time
 * rather than deciding the question. Whether a code is still live is the
 * screen's to answer, and each flow answers it with its own lifetime.
 */
describe("when the email was sent", () => {
  beforeEach(() => {
    sessionStorage.clear();
  });

  it("records the moment, so a screen can tell live from stale", () => {
    const before = Date.now();
    rememberSentEmail({ kind: "otp", email: "amara.eze@example.com" });

    const sent = readSentEmail();
    expect(sent?.at).toBeGreaterThanOrEqual(before);
    expect(sent?.at).toBeLessThanOrEqual(Date.now());
  });

  it("treats a value written before this existed as having no time", () => {
    // Back-compatibility with a tab that was open across the deploy. Reading
    // it as "just now" would resume a flow that may be hours old, which is
    // the bug; reading it as absent makes the screen ask again, which is safe.
    sessionStorage.setItem(
      "prepeet.sent-email",
      JSON.stringify({ kind: "otp", email: "amara.eze@example.com" }),
    );

    expect(readSentEmail()?.at).toBeUndefined();
  });

  it("forgets on request, for somebody who typed the wrong address", () => {
    rememberSentEmail({ kind: "otp", email: "wrong@example.com" });

    forgetSentEmail();

    expect(readSentEmail()).toBeNull();
  });

  it("survives storage that throws while forgetting", () => {
    // Private windows and blocked site data genuinely throw, and failing to
    // forget must not take the screen down with it.
    const original = sessionStorage.removeItem;
    sessionStorage.removeItem = () => {
      throw new Error("blocked");
    };

    expect(() => forgetSentEmail()).not.toThrow();

    sessionStorage.removeItem = original;
  });
});
