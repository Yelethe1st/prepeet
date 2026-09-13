"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import { consumeOtp, requestTokenEmail } from "@/lib/auth/api";

import { AuthCard } from "./AuthCard";
import { LIFETIME_MINUTES } from "./lifetimes";
import { OtpForm } from "./OtpForm";
import { RequestEmailForm } from "./RequestEmailForm";
import { forgetSentEmail, rememberSentEmail, useSentEmail } from "./sentEmail";
import { TokenTrouble } from "./TokenTrouble";
import type { TokenTroubleCode } from "./TokenTrouble";
import { HOME } from "@/lib/routes";

/**
 * The one-time-code screen, from screens/otp.html.
 *
 * Both halves of the flow live here: asking where to send the code, and typing
 * the one that arrived. Which half shows is decided below, and it is the part
 * of this screen that has been wrong.
 *
 * A component rather than route code, because the route is allowed to be a
 * route and this has a state machine, a staleness rule and three branches in
 * it. The card is inside rather than outside so the heading can follow the
 * state; it changes, and a route holding a title for a state it cannot see is
 * how it came to say "Enter your one-time code" above a form asking for an
 * email address.
 */
export function OtpScreen() {
  const router = useRouter();
  const sent = useSentEmail();

  /**
   * When this screen was opened, decided once.
   *
   * Reading the clock during render is impure, which the compiler refuses and
   * is right to: the answer would change between renders. It is also the wrong
   * question. "Was a code still live when I arrived" is stable; "is one live
   * right now" would drop somebody from the boxes back to the address form
   * mid-read, throwing away a code they may be halfway through typing.
   */
  const [openedAt] = useState(() => Date.now());
  const [phase, setPhase] = useState<
    | { state: "request" }
    | { state: "enter"; email: string }
    | { state: "trouble"; code: TokenTroubleCode }
    | null
  >(null);

  // Until something happened on this screen, the stored send decides which
  // half shows, but only while the code it sent could still be alive.
  //
  // Resuming matters: asking again issues a new code and kills the one already
  // in somebody's inbox, so a reload mid-flow must not throw it away. Resuming
  // for longer than the code lives is the reported bug, and it is worse than a
  // stale screen: six empty boxes under "we emailed a six-digit code, it is
  // valid for 10 minutes", having sent nothing, about a code that expired
  // fifty minutes ago. A send with no time on it is read as stale, because it
  // comes from a tab that was open across the deploy and cannot be dated.
  const stillLive =
    sent?.kind === "otp" &&
    sent.at !== undefined &&
    openedAt - sent.at < LIFETIME_MINUTES.otp * 60_000;

  const resolved =
    phase ??
    (stillLive && sent
      ? { state: "enter" as const, email: sent.email }
      : { state: "request" as const });

  return (
    <>
      {/*
        The heading follows the half being shown. Fixed at "Enter your
        one-time code", it sat above a form asking for an email address and a
        button saying "Email me a code", telling somebody to enter a code they
        had not been sent and could not have.
      */}
      <AuthCard
        title={
          resolved.state === "request"
            ? "Sign in with a one-time code"
            : "Enter your one-time code"
        }
        wide
      >
        {resolved.state === "request" ? (
          <RequestEmailForm
            kind="otp"
            request={requestTokenEmail}
            onSent={(email) => {
              rememberSentEmail({ kind: "otp", email });
              setPhase({ state: "enter", email });
            }}
          />
        ) : null}

        {resolved.state === "enter" ? (
          <OtpForm
            email={resolved.email}
            consume={async (email, code) => {
              await consumeOtp(email, code);
            }}
            resend={(address) => requestTokenEmail("otp", address)}
            onSignedIn={() => router.push(HOME)}
            onTokenTrouble={(code) => setPhase({ state: "trouble", code })}
            onUseAnotherAddress={() => {
              // Forgotten as well as left, or the next visit resumes the
              // address somebody has just said is the wrong one.
              forgetSentEmail();
              setPhase({ state: "request" });
            }}
          />
        ) : null}

        {resolved.state === "trouble" ? (
          <TokenTrouble
            code={resolved.code}
            kind="otp"
            requestHref="/otp"
            requestLabel="Send a new code"
          />
        ) : null}
      </AuthCard>
    </>
  );
}
