import type { LucideIcon } from "lucide-react";
import type { InputHTMLAttributes, ReactNode } from "react";
import { forwardRef } from "react";

import { Icon } from "./Icon";

export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  /**
   * A glyph inside the leading edge of the field, as the prototype's
   * `.input-wrap` draws one. Decoration: it repeats the label, so it is hidden
   * from assistive technology like every other icon here.
   */
  icon?: LucideIcon;
  /**
   * A control inside the trailing edge, which in practice means the password
   * field's show and hide button. It is a child rather than a prop of its own
   * because only the caller knows what it does.
   */
  trailing?: ReactNode;
}

/**
 * A text input, ported from the `.input` block in the prototype.
 *
 * A component rather than a utility string repeated at each call site, because
 * the invalid and focus treatments are the part that gets forgotten: an input
 * that turns red only when somebody remembers to add the class is an input that
 * is sometimes silently wrong.
 *
 * It forwards its ref because the password fields are uncontrolled, so their
 * value never appears in the serialised DOM where an error reporter or session
 * replay would capture it.
 */
export const Input = forwardRef<HTMLInputElement, InputProps>(function Input(
  { className, icon, trailing, ...props },
  ref,
) {
  const field = (
    <input
      {...props}
      ref={ref}
      // The caller's classes come last so a screen can extend the base --
      // the one-time-code box widens its tracking -- without being able to
      // silently lose the invalid and focus treatments, which live in the
      // base string.
      className={[
        // The prototype's `.input` rule, value for value: 40px minimum height,
        // 8px by 12px of padding, the small type step, and the stronger of the
        // two border tokens. The port had drifted to the base type step and
        // the weaker border, which made every field in the product two pixels
        // larger and one step fainter than the design it came from.
        "min-h-10 w-full rounded-md border border-border-strong bg-surface px-3 py-2 " +
          // fg-3, not fg-muted. The muted foreground measures 3.60:1 on the
          // dark surface and 2.97:1 on the light one, both under the 4.5 text
          // needs, and a placeholder is text somebody reads while typing over
          // it. fg-3 is 6.13:1 and 5.06:1.
          "text-sm text-fg transition-colors placeholder:text-fg-3 " +
          "hover:border-fg-muted focus:border-primary disabled:cursor-not-allowed " +
          "disabled:bg-surface-3 disabled:text-fg-3 aria-invalid:border-danger",
        icon === undefined ? "" : "pl-9",
        trailing === undefined ? "" : "pr-11",
        className,
      ]
        .filter(Boolean)
        .join(" ")}
    />
  );

  if (icon === undefined && trailing === undefined) return field;

  return (
    <div className="relative flex items-center">
      {icon === undefined ? null : (
        <span className="pointer-events-none absolute left-3 text-fg-muted">
          <Icon glyph={icon} size="sm" />
        </span>
      )}
      {field}
      {trailing === undefined ? null : (
        <span className="absolute right-1.5">{trailing}</span>
      )}
    </div>
  );
});
