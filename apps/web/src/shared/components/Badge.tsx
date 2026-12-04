import type { ReactNode } from "react";

/**
 * The tones a badge may take, from the `.badge-*` set in components.css.
 *
 * A union rather than a free class, because the tones are a vocabulary: six
 * meanings that the whole product uses the same way, and a seventh invented at
 * a call site is a colour that means something on one screen only.
 */
export type BadgeTone =
  "neutral" | "primary" | "success" | "warning" | "danger" | "info" | "outline";

const tones: Record<BadgeTone, string> = {
  neutral: "bg-neutral-soft text-neutral-fg",
  primary: "bg-primary-soft text-primary-soft-fg",
  success: "bg-success-soft text-success-fg",
  warning: "bg-warning-soft text-warning-fg",
  danger: "bg-danger-soft text-danger-fg",
  info: "bg-info-soft text-info-fg",
  outline: "border-border-strong text-fg-2",
};

export interface BadgeProps {
  tone: BadgeTone;
  /** The prototype's `.badge-lg`, for a badge that is read rather than scanned. */
  size?: "sm" | "lg";
  children: ReactNode;
}

/**
 * A status pill, ported from the `.badge` block.
 *
 * `tone` is required rather than defaulted. A badge is a claim about state, and
 * the default would be whichever tone was convenient, which is how "neutral"
 * ends up on a failure.
 *
 * Nothing here is carried by colour alone: a badge always contains its own
 * word. That is not a style rule but the reason the component takes children
 * rather than a status prop it could render as a dot. A row that says
 * "Reviewed" stays distinguishable from one that says "Processing" in
 * greyscale, at any contrast setting, and when read aloud.
 */
export function Badge({ tone, size = "sm", children }: BadgeProps) {
  return (
    <span
      className={[
        "inline-flex items-center gap-[5px] rounded-pill border border-transparent",
        // Never wider than where it sits (A11Y-07). A status word fits on
        // one line anyway; a long label, such as a competency name, wraps
        // inside the pill instead of pushing a 320px page sideways, which
        // nowrap did on the results screen.
        "max-w-full font-semibold tracking-[0.02em] [overflow-wrap:anywhere]",
        size === "lg" ? "min-h-7 px-3 text-xs" : "min-h-[22px] px-2 text-2xs",
        tones[tone],
      ].join(" ")}
    >
      {children}
    </span>
  );
}
