import type { ReactNode } from "react";

export interface SectionHeadProps {
  title: string;
  /**
   * A count beside the title, as `.section-title .count` shows one.
   *
   * A string rather than a number, because the useful ones are not bare counts:
   * the prototype writes "1 to 6 of 12". A component that took a number could
   * only ever render the least useful version.
   */
  count?: string;
  /** The link to the full thing, right-aligned. `.section-head .link`. */
  action?: ReactNode;
  /** Set when a landmark is labelled by this heading. */
  id?: string;
}

/**
 * The heading above a block within a page: `.section-head` from layout.css.
 *
 * A section heading is always `h2`. Every screen that uses this has exactly one
 * `h1`, in PageHeader, and its sections sit directly under it, so the level is
 * not a decision a call site should be able to get wrong. A screen that needs a
 * third level writes its own heading, which is the signal that it has grown a
 * structure worth thinking about rather than a prop worth adding.
 */
export function SectionHead({ title, count, action, id }: SectionHeadProps) {
  return (
    <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
      <h2 id={id} className="flex items-center gap-2 text-md font-semibold">
        {title}
        {count === undefined ? null : (
          <span className="text-xs font-semibold text-fg-3">{count}</span>
        )}
      </h2>
      {action}
    </div>
  );
}
