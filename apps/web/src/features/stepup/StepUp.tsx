"use client";

import { useMutation } from "@tanstack/react-query";
import { useId, useState, type FormEvent } from "react";

import { ApiError } from "@/lib/api/client";
import { Button } from "@/shared/components";

import { reauthenticate, requestReauthenticationCode } from "@/lib/auth/api";

/**
 * The recovery for STEP_UP_REQUIRED: proving who you are again, where you
 * are, without signing out.
 *
 * Some capabilities need a recent sign-in, deleting practice history among
 * them, and until this existed the only answer was "sign in again", which
 * lost whatever was on screen. Two proofs, code first. Every account has an
 * address and a code reaches it; only some accounts have a password, and
 * nobody who signs in by link, by code or through a provider, which is every
 * screening candidate, could have used a password prompt at all.
 *
 * A feature of its own, so any screen can use it without one feature
 * importing another: a screen that can meet STEP_UP_REQUIRED takes a
 * renderStepUp prop, and its route supplies this. onConfirmed is where the
 * screen retries its own action.
 */
/** What a screen hands the prompt: where to go once proved, or on cancel. */
export interface StepUpProps {
  onConfirmed: () => void;
  onCancel: () => void;
}

export function StepUp({ onConfirmed, onCancel }: StepUpProps) {
  const [method, setMethod] = useState<"choose" | "code" | "password">(
    "choose",
  );
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const codeId = useId();
  const passwordId = useId();

  const send = useMutation({
    mutationFn: () => requestReauthenticationCode(),
    onSuccess: () => setMethod("code"),
  });
  const prove = useMutation({
    mutationFn: (proof: { code: string } | { password: string }) =>
      reauthenticate(proof),
    onSuccess: () => onConfirmed(),
  });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    setProblem(null);
    if (method === "code") {
      if (!/^\d{6}$/.test(code)) {
        setProblem("The code is six digits, from the email we just sent.");
        return;
      }
      prove.mutate({ code });
      return;
    }
    if (password === "") {
      setProblem("Enter your password.");
      return;
    }
    prove.mutate({ password });
  };

  const failure = send.error ?? prove.error;
  const message =
    problem ??
    (failure instanceof ApiError
      ? failure.message
      : failure
        ? "That did not work. Nothing changed; try again."
        : null);

  return (
    <div
      role="group"
      aria-label="Confirm it's you"
      className="space-y-2 rounded-md border border-border bg-surface px-3 py-3 text-sm"
    >
      <p className="font-semibold">Confirm it&apos;s you</p>
      <p className="text-fg-2">
        For your protection, this needs a recent sign-in. Confirm it&apos;s you
        and it will go ahead, without signing you out.
      </p>

      {method === "choose" ? (
        <div className="flex flex-wrap gap-2">
          <Button size="sm" busy={send.isPending} onClick={() => send.mutate()}>
            Email me a code
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setMethod("password")}
          >
            Use my password instead
          </Button>
        </div>
      ) : (
        <form noValidate onSubmit={submit} className="space-y-2">
          {method === "code" ? (
            <div className="space-y-1">
              <label htmlFor={codeId} className="font-semibold">
                The 6-digit code we emailed you
              </label>
              <input
                id={codeId}
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                value={code}
                onChange={(event) =>
                  setCode(event.target.value.replace(/\D/g, ""))
                }
                className="w-40 rounded-md border border-border-strong bg-surface px-3 py-2 font-mono tracking-[0.3em]"
              />
            </div>
          ) : (
            <div className="space-y-1">
              <label htmlFor={passwordId} className="font-semibold">
                Password
              </label>
              <input
                id={passwordId}
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                className="w-full max-w-xs rounded-md border border-border-strong bg-surface px-3 py-2"
              />
            </div>
          )}
          <div className="flex flex-wrap gap-2">
            <Button type="submit" size="sm" busy={prove.isPending}>
              Confirm
            </Button>
            {method === "password" ? (
              <Button size="sm" variant="ghost" onClick={() => send.mutate()}>
                Email me a code instead
              </Button>
            ) : (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => setMethod("password")}
              >
                Use my password instead
              </Button>
            )}
          </div>
        </form>
      )}

      {message ? (
        <p role="alert" className="font-semibold text-danger">
          {message}
        </p>
      ) : null}
      <Button size="sm" variant="ghost" onClick={onCancel}>
        Cancel
      </Button>
    </div>
  );
}
