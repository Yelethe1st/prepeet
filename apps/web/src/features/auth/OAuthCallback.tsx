"use client";

import { useMutation } from "@tanstack/react-query";
import type { LucideIcon } from "lucide-react";
import { Check, CircleDashed, Clock, Loader, X } from "lucide-react";
import { useEffect, useState } from "react";

import { ApiError } from "@/lib/api/client";
import { completeOAuth } from "@/lib/auth/api";
import { Banner, ButtonLink, Icon, TextLink } from "@/shared/components";

import { ProviderMark } from "./ProviderMark";
import { HOME } from "@/lib/routes";

/** After this long with no answer, say so rather than spin silently. */
export const SLOW_AFTER_MS = 6000;

/**
 * Why a sign-in fails here, in the words the prototype uses.
 *
 * Kept as a list because all three are true of every failure and none of them
 * can be told apart from the outside: the server answers one refusal for a
 * forged state and a replayed one on purpose, so the screen cannot narrow it
 * either. Saying which three things it usually is beats claiming to know.
 */
const reasons = [
  "The sign-in was started in one tab and finished in another, so the one-time state value no longer matched.",
  "More than ten minutes passed on the provider's consent screen and the authorisation code expired.",
  "The callback link was copied and opened somewhere else. Codes are bound to the browser that started them.",
];

/**
 * What a stage can be, as `.stage`, `.stage.active`, `.stage.delayed`,
 * `.stage.done` and `.stage.failed` draw it.
 */
type StageStatus = "idle" | "active" | "delayed" | "done" | "failed";

const glyphs: Record<StageStatus, LucideIcon> = {
  idle: CircleDashed,
  active: Loader,
  delayed: Clock,
  done: Check,
  failed: X,
};

const iconTones: Record<StageStatus, string> = {
  idle: "bg-surface-3 text-fg-muted",
  active: "bg-primary text-primary-fg",
  delayed: "bg-warning-soft text-warning",
  done: "bg-success-soft text-success",
  failed: "bg-danger-soft text-danger",
};

/**
 * Said, because the icons are not. The circle's colour is the only visible
 * difference between a stage that is waiting and one that is done, and a
 * screen reader gets neither the colour nor the glyph.
 */
const statusWords: Record<StageStatus, string> = {
  idle: "Not started",
  active: "In progress",
  delayed: "Taking longer than usual",
  done: "Done",
  failed: "Failed",
};

/**
 * A duration as the prototype's `.stage-time` shows one: tenths of a second.
 * The first stage is a check on the query string and completes in less time
 * than that resolution has, which is said as such rather than rounded to a
 * zero that reads as nothing having been measured.
 */
function seconds(ms: number): string {
  return ms < 100 ? "<0.1s" : `${(ms / 1000).toFixed(1)}s`;
}

/**
 * The screen a provider redirects back to: IAM-08, from oauth-callback.html.
 *
 * # The stages are true
 *
 * The prototype shows three stages with per-stage timings, ticking over as
 * each completes. The first port left them out: there is one request here, and
 * three stages advancing on a timer would have been an animation pretending to
 * be telemetry, on the screen where somebody is waiting to find out whether
 * they are signed in.
 *
 * They are back, and each one moves on something that happened rather than on
 * the clock. The provider's redirect either carried a code and the anti-forgery
 * state or it did not, which is known on arrival. The server either has
 * answered or has not, which is the request's own state. The navigation to the
 * workspace either has started or has not. The times beside them are measured
 * from arrival, not scripted. What the prototype animated, this reports.
 *
 * The one stage that cannot be told apart from the outside is the middle one:
 * the server verifies the state, exchanges the code and finds the account in a
 * single request, and this screen cannot see which part it is in. So that is
 * one stage, and its subtitle says all three things it covers.
 *
 * # Slow
 *
 * After six seconds the middle stage is marked as taking longer, the heading
 * says the sign-in is still completing, and email is offered as a way out. The
 * request is not abandoned: a late answer is still an answer, and cancelling on
 * a person's behalf would turn a slow directory into a failed sign-in.
 *
 * # Failure
 *
 * A failure never leaves somebody stranded. The fifth criterion asks that a
 * provider failure land on a screen naming what happened and offering email
 * and password, which is what the error state does, with the reference to
 * quote and the sign-in link beneath it.
 */
export function OAuthCallback({
  provider,
  providerLabel,
  state,
  code,
  providerError,
  onSignedIn,
}: {
  provider: string;
  providerLabel: string;
  /** The anti-forgery value the provider handed back, or empty if it did not. */
  state: string;
  code: string;
  /** What the provider itself reported, when it declined rather than redirected. */
  providerError: string;
  onSignedIn: (destination: string) => void;
}) {
  // When the screen was reached, so a stage's time is how long it actually
  // took. Read once: the clock at first render is the arrival.
  const [arrivedAt] = useState(() => performance.now());
  const [matchedAfterMs, setMatchedAfterMs] = useState<number | null>(null);
  const [tookLong, setTookLong] = useState(false);

  const finish = useMutation({
    mutationFn: () => completeOAuth(provider, state, code),
    onSuccess: (completed) => {
      setMatchedAfterMs(performance.now() - arrivedAt);
      // Where the sign-in was started from, which the server validated when
      // it stored it. Empty when none was given or the one given was refused,
      // and the practice list is the default a candidate expects to land on.
      onSignedIn(completed.redirect_to || HOME);
    },
  });

  // Fired once, on arrival. The provider has already redirected; there is
  // nothing to ask the person and nothing for them to press.
  const { mutate } = finish;
  useEffect(() => {
    if (providerError !== "" || state === "" || code === "") return;
    mutate();
  }, [mutate, providerError, state, code]);

  useEffect(() => {
    if (!finish.isPending) return;
    const timer = setTimeout(() => setTookLong(true), SLOW_AFTER_MS);
    return () => clearTimeout(timer);
  }, [finish.isPending]);

  const missing = state === "" || code === "";
  const failed = providerError !== "" || missing || finish.isError;

  if (failed) {
    const failure = finish.error instanceof ApiError ? finish.error : undefined;
    return (
      <div className="mx-auto w-full max-w-[480px] py-8">
        <h1 className="font-display text-2xl tracking-[-0.02em]">
          We could not finish that sign-in
        </h1>

        <Banner tone="danger">
          <strong>
            {providerError === ""
              ? (failure?.message ??
                "Something went wrong between your provider and Prepeet.")
              : `${providerLabel} did not complete the sign-in.`}
          </strong>
          {/*
            fg-2, not fg-3. The muted foreground on the danger surface measures
            4.48:1 in the light theme, under the 4.5 it needs, which the
            contrast sweep caught and looking at it would not have.
          */}
          <p className="mt-1 text-xs text-fg-2">
            No account details were exchanged. Starting again from the sign-in
            page fixes almost every case.
          </p>
        </Banner>

        <div className="mt-6 rounded-md border border-border bg-surface-2 p-4">
          <h2 className="mb-2 text-sm font-semibold">Why this happens</h2>
          <ul className="flex flex-col gap-2 text-sm leading-[1.55] text-fg-2">
            {reasons.map((reason) => (
              <li key={reason}>{reason}</li>
            ))}
          </ul>
        </div>

        <div className="mt-6">
          <ButtonLink href="/login" block>
            Back to sign in
          </ButtonLink>
        </div>

        <p className="mt-4 text-xs text-fg-3">
          {/*
            Only with something to quote. An empty reference drew "Reference ·"
            with nothing after it, which reads as a value that failed to load.
          */}
          {!failure?.requestId ? null : (
            <>
              Reference <span className="font-mono">{failure.requestId}</span>{" "}
              ·{" "}
            </>
          )}
          <TextLink href="/login">
            Sign in with your email and password
          </TextLink>
        </p>
      </div>
    );
  }

  // Slow only while still waiting. A late answer that then arrives is a
  // completed sign-in, not a slow one.
  const slow = tookLong && finish.isPending;

  const matchStatus: StageStatus = finish.isSuccess
    ? "done"
    : slow
      ? "delayed"
      : finish.isPending
        ? "active"
        : "idle";

  const stages: {
    key: string;
    name: string;
    sub: string;
    status: StageStatus;
    time: string | null;
  }[] = [
    {
      key: "verify",
      name: "Verifying the provider response",
      sub: "Checking that a code and the anti-forgery state value came back",
      status: "done",
      time: seconds(0),
    },
    {
      key: "match",
      name: "Matching your Prepeet account",
      sub: `Exchanging the code with ${providerLabel} and finding the account that identity belongs to`,
      status: matchStatus,
      time:
        matchedAfterMs !== null
          ? seconds(matchedAfterMs)
          : slow
            ? `${SLOW_AFTER_MS / 1000}s+`
            : null,
    },
    {
      key: "load",
      name: "Loading your workspace",
      sub: "Reading your role and tenant, and opening where you started from",
      status: finish.isSuccess ? "active" : "idle",
      time: null,
    },
  ];

  const status = finish.isSuccess
    ? "Signed in. Opening your workspace…"
    : slow
      ? "Still working. You can wait, or cancel and sign in with email."
      : finish.isPending
        ? "Matching your Prepeet account…"
        : "Verifying the provider response…";

  return (
    <div className="mx-auto w-full max-w-[480px] py-8 text-center">
      {/*
        The prototype's `#cb-emblem`: a 76px ring turning around the mark of
        the provider somebody pressed on the sign-in screen. The ring is the
        `.spinner` rule at that size, and it is the one moving thing on the
        page; the global reduced-motion rule stops it.
      */}
      <div className="mb-[22px] flex justify-center">
        <div className="relative grid size-[76px] place-items-center">
          <div
            className="absolute inset-0 animate-spin rounded-full border-[3px] border-border-strong border-t-primary"
            aria-hidden="true"
          />
          <ProviderMark
            provider={{ id: provider, label: providerLabel }}
            size="lg"
          />
        </div>
      </div>

      {/* `#cb-title` overrides the card's 2xl heading to xl on this screen. */}
      <h1 className="font-display text-xl tracking-[-0.02em]">
        {slow
          ? `Still completing sign-in with ${providerLabel}`
          : `Completing sign-in with ${providerLabel}…`}
      </h1>
      <p className="mt-2 text-sm leading-[1.55] text-fg-2">
        {slow
          ? "Your provider answered, but matching your account is slower than normal. You can wait or start again with email."
          : "Do not close this tab. You will be redirected automatically, and this normally takes a few seconds."}
      </p>

      {slow ? (
        <div className="mt-[18px] text-left">
          <Banner tone="warning">
            <strong>This is taking longer than usual.</strong>
            <p className="mt-1 leading-[1.5]">
              Your provider has answered, but our lookup for your account is
              slow right now. We are still trying, and you do not need to do
              anything.
            </p>
          </Banner>
        </div>
      ) : null}

      {/*
        `.stages`: a 28px icon column, the name and its subtitle, and the time
        in a monospace column, 4px between rows.
      */}
      <ol
        aria-label="Sign-in progress"
        className="mt-2 mb-[18px] flex flex-col gap-1 text-left"
      >
        {stages.map((stage) => {
          const current =
            stage.status === "active" || stage.status === "delayed";
          return (
            <li
              key={stage.key}
              aria-current={current ? "step" : undefined}
              className={`grid grid-cols-[28px_1fr_auto] items-center gap-3 rounded-md px-3 py-2.5 text-sm ${
                stage.status === "active" ? "bg-primary-soft" : ""
              }`}
            >
              <span
                className={`grid size-7 place-items-center rounded-full ${iconTones[stage.status]}`}
              >
                <Icon glyph={glyphs[stage.status]} size="sm" />
              </span>
              <span>
                <span className="sr-only">{statusWords[stage.status]}. </span>
                <span className="font-semibold text-fg">{stage.name}</span>
                <span className="block text-xs text-fg-3">{stage.sub}</span>
              </span>
              <span className="font-mono text-2xs text-fg-3">
                {stage.time ?? ""}
              </span>
            </li>
          );
        })}
      </ol>

      {/*
        Announced, and only what is true at the time. A live region that says
        "working" from the first frame is a region that has said nothing by
        the time it matters.
      */}
      <p
        className="min-h-[1.4em] text-xs text-fg-3"
        role="status"
        aria-live="polite"
      >
        {status}
      </p>

      <div className="mt-[18px] flex justify-center gap-2">
        {slow ? (
          <ButtonLink href="/login" variant="secondary">
            Cancel and use email instead
          </ButtonLink>
        ) : (
          <ButtonLink href="/login" variant="ghost" size="sm">
            Cancel and return to sign in
          </ButtonLink>
        )}
      </div>
    </div>
  );
}
