"use client";

import { useId, useRef } from "react";
import type { ClipboardEvent, KeyboardEvent } from "react";

/** How many digits the code has. The server's, mirrored by otpSchema. */
const DIGITS = 6;

export interface OtpCodeProps {
  /** The code so far, zero to six digits. */
  value: string;
  onChange: (next: string) => void;
  /** Marks every box invalid, for when the server refused the code. */
  invalid?: boolean;
}

/**
 * The six-box code entry, ported from screens/otp.html.
 *
 * The first port used one input on the argument that six inputs for one value
 * fight paste, autofill and focus order. That is true of a naive version and
 * not of this one, and the prototype had already said so: its own hint
 * promises paste into any box, arrow keys between boxes and backspace to
 * correct. Those are behaviours to implement rather than reasons to abandon
 * the design.
 *
 * So the properties are kept rather than traded away. A whole code pasted into
 * any box fills all six, because a code arrives in an email and is copied in
 * one piece and a control that took only the first character would be the
 * worst thing this screen could do. `one-time-code` sits on the first box
 * alone, so a phone offers the code once rather than six times. Every box says
 * which digit it is, and a live region counts them, because somebody who
 * cannot see six boxes filling up has no other way to know where they are.
 *
 * The value is one string. Six pieces of state for one code is how a control
 * like this ends up disagreeing with the form it is in.
 */
export function OtpCode({ value, onChange, invalid }: OtpCodeProps) {
  const id = useId();
  const boxes = useRef<(HTMLInputElement | null)[]>([]);

  const digits = value.split("");

  function focus(index: number) {
    boxes.current[Math.min(Math.max(index, 0), DIGITS - 1)]?.focus();
  }

  /** Replaces one position, keeping the string the single source of truth. */
  function setDigit(index: number, digit: string) {
    const next = Array.from({ length: DIGITS }, (_, at) =>
      at === index ? digit : (digits[at] ?? ""),
    )
      .join("")
      // Trailing gaps are not meaningful: a code is filled left to right, and
      // a string with a hole in it would make "5 of 6" ambiguous.
      .trimEnd();
    onChange(next);
  }

  /** Fills from the first box, whatever received the digits. */
  function fill(code: string) {
    const next = code.replace(/\D/g, "").slice(0, DIGITS);
    onChange(next);
    focus(Math.min(next.length, DIGITS - 1));
  }

  function type(index: number, typed: string) {
    const typedDigits = typed.replace(/\D/g, "");
    // More than one digit in a single box means it was not typed: a phone
    // filling the whole code from `one-time-code`, or a paste the browser
    // delivered as input. Either way it is the whole code, not this box's.
    if (typedDigits.length > 1) {
      fill(typedDigits);
      return;
    }
    if (typedDigits === "") return;
    setDigit(index, typedDigits);
    focus(index + 1);
  }

  function keyDown(index: number, event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === "ArrowLeft") {
      event.preventDefault();
      focus(index - 1);
      return;
    }
    if (event.key === "ArrowRight") {
      event.preventDefault();
      focus(index + 1);
      return;
    }
    if (event.key === "Home") {
      event.preventDefault();
      focus(0);
      return;
    }
    if (event.key === "End") {
      event.preventDefault();
      focus(DIGITS - 1);
      return;
    }
    if (event.key === "Backspace") {
      event.preventDefault();
      // An empty box sends the caret back and clears what is there, which is
      // what the prototype's hint promises and what somebody correcting a
      // typo does without thinking about it.
      const target = digits[index] === undefined ? index - 1 : index;
      if (target < 0) return;
      setDigit(target, "");
      focus(target);
    }
  }

  function paste(event: ClipboardEvent<HTMLInputElement>) {
    event.preventDefault();
    // From the first box regardless of which one received it, because the hint
    // promises "paste the whole code into any box" and somebody pasting a
    // whole code into the fourth box means the whole code, not its tail.
    fill(event.clipboardData.getData("text"));
  }

  return (
    <fieldset className="border-0 p-0">
      <legend className="mb-2 text-sm font-semibold text-fg" id={`${id}-label`}>
        Six-digit code
      </legend>

      <div
        className="flex justify-between gap-2"
        role="group"
        aria-labelledby={`${id}-label`}
        aria-describedby={`${id}-help`}
      >
        {Array.from({ length: DIGITS }, (_, index) => (
          <input
            key={index}
            ref={(box) => {
              boxes.current[index] = box;
            }}
            type="text"
            inputMode="numeric"
            pattern="[0-9]*"
            maxLength={1}
            // On the first box alone. On every box a phone offers the same
            // code six times, once per field it thinks it can fill.
            autoComplete={index === 0 ? "one-time-code" : "off"}
            aria-label={`Digit ${index + 1} of ${DIGITS}`}
            aria-invalid={invalid ? true : undefined}
            value={digits[index] ?? ""}
            onChange={(event) => type(index, event.target.value)}
            onKeyDown={(event) => keyDown(index, event)}
            onPaste={paste}
            // Selected on focus, so typing over a digit replaces it. Without
            // this a full box refuses the keystroke: maxLength is 1 and there
            // is nothing to overwrite.
            onFocus={(event) => event.target.select()}
            className="h-14 w-full max-w-14 rounded-md border border-border bg-surface text-center font-mono text-xl font-bold text-fg transition-colors hover:border-fg-muted focus:border-primary aria-invalid:border-danger max-[420px]:h-12 max-[420px]:text-lg"
          />
        ))}
      </div>

      <p className="mt-2.5 text-xs leading-snug text-fg-3" id={`${id}-help`}>
        Type the digits, or paste the whole code into any box. Use the left and
        right arrow keys to move between boxes and backspace to correct.
      </p>
      <p className="mt-0.5 text-xs text-fg-3" role="status" aria-live="polite">
        {value.length} of {DIGITS} digits entered.
      </p>
    </fieldset>
  );
}
