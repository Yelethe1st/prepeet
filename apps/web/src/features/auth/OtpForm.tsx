"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { ArrowLeft, Mail, Send } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { Controller, useForm, useWatch } from "react-hook-form";

import { ApiError } from "@/lib/api/client";
import { Banner, Button, Icon } from "@/shared/components";

import { RESEND_COOLDOWN_SECONDS, lifetimePhrase } from "./lifetimes";
import { OtpCode } from "./OtpCode";
import { otpSchema } from "./schemas";
import type { OtpInput } from "./schemas";
import { maskEmail } from "./sentEmail";
import type { TokenTroubleCode } from "./TokenTrouble";

/**
 * The code entry, ported from screens/otp.html.
 *
 * The first port kept the lead and the submit button and left the rest: one
 * input instead of six boxes, no way to ask for another code, and neither of
 * the alternatives the prototype offers. Somebody whose code never arrived had
 * one move on this screen, which was to leave it.
 *
 * What still does not port, and why. The prototype's "2 attempts remaining"
 * counter: the server does not report a count, and inventing one here would
 * drift from the cap it claims to describe. Its recovery-code dialog: recovery
 * codes do not exist in the product yet, and a link to nothing is worse than
 * no link. The locked state is not inline either; it arrives as its own
 * outcome and the trouble screen says it, which is where every other dead
 * token is explained.
 */

interface OtpFormProps {
  email: string;
  consume: (email: string, code: string) => Promise<void>;
  /** Sends another code to the same address. */
  resend: (email: string) => Promise<void>;
  onSignedIn: () => void;
  /** Called when the code is dead: too many wrong guesses, or expired. */
  onTokenTrouble: (code: TokenTroubleCode) => void;
  /**
   * Called when somebody wants to send the code somewhere else.
   *
   * Not in the prototype, because the prototype's screen never chose the
   * address: it arrives already sent. This screen asks for it and then
   * remembers, so a typo would otherwise trap somebody on six boxes for an
   * address they cannot correct, with a resend that goes to the same place.
   */
  onUseAnotherAddress: () => void;
}

export function OtpForm({
  email,
  consume,
  resend,
  onSignedIn,
  onTokenTrouble,
  onUseAnotherAddress,
}: OtpFormProps) {
  const [failure, setFailure] = useState<string | null>(null);
  const [resent, setResent] = useState(false);
  const [resendFailure, setResendFailure] = useState<string | null>(null);
  const [cooldown, setCooldown] = useState(0);
  const [resending, setResending] = useState(false);

  const {
    control,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<OtpInput>({
    resolver: zodResolver(otpSchema),
    mode: "onSubmit",
    defaultValues: { code: "" },
  });

  /**
   * useWatch rather than watch.
   *
   * watch is opaque to the React compiler, which then skips this component
   * entirely and says so as a lint warning. RegisterForm hit the same thing.
   */
  const code = useWatch({ control, name: "code" }) ?? "";

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = setInterval(
      () => setCooldown((left) => Math.max(0, left - 1)),
      1000,
    );
    return () => clearInterval(timer);
  }, [cooldown]);

  async function submit(values: OtpInput) {
    setFailure(null);
    try {
      await consume(email, values.code);
      onSignedIn();
    } catch (error) {
      if (error instanceof ApiError) {
        if (error.code === "CODE_ATTEMPTS_EXHAUSTED") {
          onTokenTrouble("CODE_ATTEMPTS_EXHAUSTED");
          return;
        }
        if (error.code === "TOKEN_EXPIRED") {
          onTokenTrouble("TOKEN_EXPIRED");
          return;
        }
        // A wrong code stays inline: the person retypes rather than starts
        // over, and the prototype's wording carries the supersession rule.
        setFailure(
          "That code is not right. Check the most recent email: older codes stop working as soon as a new one is sent.",
        );
        return;
      }
      throw error;
    }
  }

  async function sendAnother() {
    if (resending) return;
    setResending(true);
    setResendFailure(null);
    try {
      await resend(email);
      setResent(true);
      setCooldown(RESEND_COOLDOWN_SECONDS);
    } catch (error) {
      if (error instanceof ApiError && error.code === "RESEND_COOLING_DOWN") {
        // The server's wait replaces the estimate, because this is the one
        // being enforced.
        setCooldown(
          error.retryAfterSeconds > 0
            ? error.retryAfterSeconds
            : RESEND_COOLDOWN_SECONDS,
        );
        return;
      }
      setResendFailure(
        error instanceof ApiError
          ? error.message
          : "That did not send. Try again in a moment.",
      );
    } finally {
      setResending(false);
    }
  }

  return (
    <div>
      <p className="text-sm text-fg-2">
        We emailed a six-digit code to <strong>{maskEmail(email)}</strong>. It
        is valid for {lifetimePhrase("otp")}.
      </p>

      {failure ? (
        <div className="mt-4">
          <Banner tone="danger">{failure}</Banner>
        </div>
      ) : null}

      <form
        className="mt-5"
        onSubmit={(event) => void handleSubmit(submit)(event)}
        noValidate
      >
        <Controller
          control={control}
          name="code"
          render={({ field }) => (
            <OtpCode
              value={field.value}
              onChange={(next) => {
                // Cleared as soon as somebody starts correcting. A refusal
                // left on screen while the code changes describes a code that
                // is no longer there.
                setFailure(null);
                field.onChange(next);
              }}
              invalid={Boolean(errors.code) || Boolean(failure)}
            />
          )}
        />

        {errors.code ? (
          <p className="mt-1.5 text-xs font-medium text-danger-fg" role="alert">
            {errors.code.message}
          </p>
        ) : null}

        <div className="mt-[18px]">
          <Button
            type="submit"
            variant="primary"
            size="lg"
            block
            // Disabled until the code is whole, as the prototype's is.
            // Submitting five digits to be told they are five digits is a
            // round trip to learn what the screen already knows.
            disabled={code.length < 6 || isSubmitting}
          >
            {isSubmitting ? "Checking…" : "Verify and sign in"}
          </Button>
        </div>
      </form>

      <div className="mt-[18px] rounded-lg border border-border bg-surface-2 p-4">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <strong className="text-sm">Code not arrived?</strong>
            <p className="mt-0.5 text-xs leading-snug text-fg-3">
              Sending a new code cancels the previous one immediately.
            </p>
          </div>
          <Button
            type="button"
            variant="secondary"
            onClick={() => void sendAnother()}
            disabled={resending || cooldown > 0}
          >
            <Icon glyph={Send} size="sm" />
            Send a new code
          </Button>
        </div>

        <p className="mt-2 text-xs text-fg-3" role="status" aria-live="polite">
          {cooldown > 0
            ? `A new code can be sent in ${cooldown} seconds.`
            : resent
              ? "A new code is on its way. The previous one no longer works."
              : "You can request a new code now."}
        </p>

        {resendFailure ? (
          <p className="mt-2 text-xs font-medium text-danger-fg" role="alert">
            {resendFailure}
          </p>
        ) : null}

        <p className="mt-2.5 text-xs text-fg-3">
          Not that address?{" "}
          <button
            type="button"
            onClick={onUseAnotherAddress}
            className="font-semibold text-primary underline decoration-primary/40 underline-offset-2 hover:decoration-primary"
          >
            Use a different address
          </button>
          .
        </p>
      </div>

      <hr className="my-[22px] border-border" />

      <ul className="flex flex-col gap-2 text-sm">
        <li className="flex items-center gap-2">
          <span className="text-fg-3">
            <Icon glyph={Mail} size="sm" />
          </span>
          <Link href="/magic-link">Email me a sign-in link instead</Link>
        </li>
        <li className="flex items-center gap-2">
          <span className="text-fg-3">
            <Icon glyph={ArrowLeft} size="sm" />
          </span>
          <Link href="/login">Back to sign in</Link>
        </li>
      </ul>
    </div>
  );
}
