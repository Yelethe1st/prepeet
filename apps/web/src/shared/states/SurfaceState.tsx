import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { Icon } from "@/shared/components";

/**
 * The prototype's `.state` block, on the card the prototype always puts it on:
 * a glyph in a tile, a centred heading, a short explanation bounded to a
 * readable measure, and the actions underneath. Every named state in this
 * directory renders through it, so the eleven states of the cross-journey
 * contract stay one recognisable shape rather than eleven dialects of
 * "something is off".
 *
 * The role is decided by the state that owns the copy, not here: a failure
 * interrupts as an alert, everything else waits as a status or says nothing.
 *
 * # The surface, and the glyph
 *
 * Both were absent, and this file used to say icons were absent because no
 * screen had needed one. A screen did. A new account meets an empty state on
 * every destination it opens, so this is the first thing the product shows
 * almost everybody, and what it showed was two lines of centred text floating
 * in the middle of a blank page, which reads as a screen that failed to load
 * rather than as one with nothing in it yet. The prototype never draws a bare
 * state; it draws one on a card with a 56px tile above the heading, and the
 * tile is most of what makes the difference.
 *
 * The glyph stays optional and stays decoration. A state that does not pass
 * one has not chosen a glyph, which is different from having a hole where one
 * should be, and the heading and the copy carry the meaning either way.
 */
export function SurfaceState({
  role,
  heading,
  headingId,
  icon,
  children,
  actions,
}: {
  role?: "alert" | "status";
  heading: string;
  /** Set when the enclosing card labels itself by this heading. */
  headingId?: string;
  /** `.state-icon`: the glyph in its tile, above the heading. */
  icon?: LucideIcon;
  children: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <div
      role={role}
      className={
        "flex flex-col items-center gap-[10px] rounded-lg border border-border " +
        "bg-surface px-6 py-12 text-center shadow-xs"
      }
    >
      {icon === undefined ? null : (
        <div className="mb-1 grid size-14 place-items-center rounded-lg bg-surface-3 text-fg-3">
          <Icon glyph={icon} size="lg" />
        </div>
      )}
      <h3 id={headingId} className="text-md font-semibold">
        {heading}
      </h3>
      <div className="max-w-[420px] text-sm leading-[1.55] text-fg-2">
        {children}
      </div>
      {actions ? (
        <div className="mt-2 flex flex-wrap justify-center gap-2">
          {actions}
        </div>
      ) : null}
    </div>
  );
}
