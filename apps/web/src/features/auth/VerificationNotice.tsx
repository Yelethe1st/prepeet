"use client";

import { useEffect, useState } from "react";

import { ApiError } from "@/lib/api/client";
import { Banner, Button } from "@/shared/components";

/**
 * A standing notice that the signed-in address is not confirmed.
 *
 * DEC-25 lets an unverified address sign in, read and practise, and refuses
 * everything whose cost falls on somebody else. The policy was enforced and
 * invisible: nothing said the address was unconfirmed, so the first anybody
 * heard of it was a refusal on an action they had already decided to take, and
 * that refusal offered no way to fix the cause.
 *
 * Two things it deliberately is not. It is not alarming: nothing is broken and
 * nothing is suspended, and a warning about an unconfirmed address that implies
 * the account is at risk is the exact shape of the phishing it should not teach
 * people to trust. And it does not ask for the address again, because the
 * session already knows it; a form here would invite somebody to type a second
 * address and wonder which account they had confirmed.
 */
export interface VerificationNoticeProps {
  /** The signed-in address. Shown, and what the fresh link is sent to. */
  email: string;
  resend: (email: string) => Promise<void>;
}

export function VerificationNotice({ email, resend }: VerificationNoticeProps) {
  const [sending, setSending] = useState(false);
  const [sent, setSent] = useState(false);
  const [cooldown, setCooldown] = useState(0);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = setInterval(
      () => setCooldown((left) => Math.max(0, left - 1)),
      1000,
    );
    return () => clearInterval(timer);
  }, [cooldown]);

  async function send() {
    if (sending) return;
    setSending(true);
    setFailure(null);
    try {
      await resend(email);
      setSent(true);
    } catch (error) {
      if (error instanceof ApiError && error.code === "RESEND_COOLING_DOWN") {
        // The server's number, not an estimate. A countdown that disagrees
        // with the one being enforced is a button that looks ready and is
        // refused, which reads as broken rather than as busy.
        setCooldown(error.retryAfterSeconds);
        return;
      }
      setFailure(
        error instanceof ApiError
          ? error.message
          : "That did not send. Try again in a moment.",
      );
    } finally {
      setSending(false);
    }
  }

  return (
    <Banner tone="info">
      <strong>Confirm your email address.</strong>
      <p className="mt-1 leading-relaxed">
        Practise, and everything you can see here, works without it. Anything
        that reaches another person waits until{" "}
        <span className="font-mono">{email}</span> is confirmed.
      </p>

      {sent ? (
        <p className="mt-2">
          A fresh link is on its way. It was sent just now.
        </p>
      ) : (
        <div className="mt-3">
          <Button
            type="button"
            variant="secondary"
            onClick={() => void send()}
            disabled={sending || cooldown > 0}
          >
            {cooldown > 0
              ? `Send a new link in ${cooldown}s`
              : "Send me a new link"}
          </Button>
        </div>
      )}

      {failure ? <p className="mt-2">{failure}</p> : null}
    </Banner>
  );
}
