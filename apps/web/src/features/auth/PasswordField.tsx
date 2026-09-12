"use client";

import { Eye, EyeOff } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { useState } from "react";
import type { UseFormRegisterReturn } from "react-hook-form";

import { Field, Icon, Input } from "@/shared/components";

export interface PasswordFieldProps {
  /** The visible label, which also names the reveal: "Show confirm password". */
  label: string;
  name: string;
  hint?: string;
  error?: string;
  /** Rendered beside the label, as sign-in does with "Forgot your password?". */
  labelAction?: ReactNode;
  /** A leading glyph, where the prototype draws one. */
  icon?: LucideIcon;
  /**
   * Required rather than defaulted. The browser offers to fill an existing
   * password or to save a new one, and a component that guessed would offer the
   * wrong one somewhere: on registration that means a password manager filling
   * the account somebody is trying to leave.
   */
  autoComplete: "current-password" | "new-password";
  /** The result of react-hook-form's `register` for this field. */
  registration: UseFormRegisterReturn;
}

/**
 * A password input with the prototype's show and hide button.
 *
 * Every password field in screens/*.html has one, and the port had it on
 * sign-in alone: registration and the reset screen shipped without it. A
 * component rather than the same twenty lines at each call site, because what
 * gets forgotten is not the glyph but the announcement of which state the
 * toggle is in.
 *
 * The reveal is not a convenience. NIST SP 800-63B asks for it because a field
 * nobody can read is a field people put a short guessable password into, and
 * the length rule here is what makes a passphrase the sensible answer. Hidden
 * on arrival, because the person who most needs to read what they typed is
 * often the person most likely to be overlooked while they type it.
 *
 * The input stays uncontrolled, so the value never reaches the serialised DOM
 * where an error reporter or a session replay would capture it. Revealing
 * changes what is painted, not what is serialised.
 */
export function PasswordField({
  label,
  name,
  hint,
  error,
  labelAction,
  icon,
  autoComplete,
  registration,
}: PasswordFieldProps) {
  const [revealed, setRevealed] = useState(false);

  // Named after the field rather than "password" flat. A screen with a password
  // and a confirmation has two of these, and two controls announcing the same
  // thing leaves somebody using a screen reader to guess which one they just
  // put on display.
  const action = `${revealed ? "Hide" : "Show"} ${label.toLowerCase()}`;

  return (
    <Field
      label={label}
      name={name}
      hint={hint}
      error={error}
      labelAction={labelAction}
    >
      {(props) => (
        <Input
          {...props}
          {...registration}
          icon={icon}
          type={revealed ? "text" : "password"}
          autoComplete={autoComplete}
          trailing={
            <button
              type="button"
              onClick={() => setRevealed(!revealed)}
              // The state is on the control, not only in its icon. A toggle
              // whose only signal is which glyph is drawn tells a screen
              // reader nothing about whether the password is on screen.
              aria-pressed={revealed}
              aria-label={action}
              className="inline-flex size-8 items-center justify-center rounded-sm text-fg-3 hover:text-fg"
            >
              <Icon glyph={revealed ? EyeOff : Eye} size="sm" />
            </button>
          }
        />
      )}
    </Field>
  );
}
