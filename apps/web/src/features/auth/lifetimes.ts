import type { TokenEmailKind } from "@/lib/auth/api";

/**
 * How long each emailed proof lives, in the browser's words.
 *
 * Mirrored from the `verifyTTL`, `resetTTL`, `magicTTL` and `otpTTL` constants
 * in `services/platform/internal/identity/flows.go`. The server is the
 * authority and the contract does not carry these numbers, so they are written
 * twice and a test asserts the two agree.
 *
 * Here rather than in each screen because prose drifts silently. The
 * registration banner promised an hour for a link the server gave thirty
 * minutes, the email said thirty, and the only way anybody found out was by
 * clicking at forty and being told the link had expired. Five screens state a
 * window; this is the one place that decides it.
 */
export const LIFETIME_MINUTES: Record<TokenEmailKind, number> = {
  verify_email: 30,
  password_reset: 30,
  magic_link: 15,
  otp: 10,
};

/**
 * The window as a screen says it.
 *
 * A helper rather than interpolation at each call site, so that a change to how
 * a duration reads is one edit rather than five, and so no screen invents its
 * own phrasing for the same fact.
 */
export function lifetimePhrase(kind: TokenEmailKind): string {
  return `${LIFETIME_MINUTES[kind]} minutes`;
}

/**
 * How long the server makes somebody wait before a second email of the same
 * kind, in seconds.
 *
 * Mirrored from the `Resend` counter in `cmd/api/main.go`, which allows one
 * email per address per flow per minute. It is only ever an opening estimate:
 * the moment the server refuses a resend it sends the wait that actually
 * holds, and that number replaces this one. A screen that kept its own guess
 * would show a button that looks ready and is refused.
 */
export const RESEND_COOLDOWN_SECONDS = 60;
