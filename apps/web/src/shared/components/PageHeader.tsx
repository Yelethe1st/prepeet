import type { ReactNode } from "react";

export interface PageHeaderProps {
  /**
   * Which part of the product this page belongs to, above the title. The
   * prototype's `.eyebrow`: "YOUR PRACTICE" over "Sessions".
   *
   * Optional, and deliberately not defaulted from the route. An eyebrow that
   * repeats the navigation item already highlighted in the sidebar is noise;
   * it earns its place when it names the grouping rather than the page.
   */
  eyebrow?: string;
  title: string;
  /** The sentence under the title. `.page-desc`, capped at 640px. */
  description?: ReactNode;
  /** The page's own actions, right-aligned on a wide screen. */
  actions?: ReactNode;
}

/**
 * The header every signed-in screen opens with: `.page-header` from layout.css.
 *
 * # Why this exists
 *
 * Because its absence was the most visible defect in the product. Nineteen
 * pages were written with `className="page-header"` and `className="page-desc"`,
 * which are the prototype's class names and were never ported: Tailwind emits
 * nothing for a class it does not recognise and warns about nothing, so every
 * page title in the signed-in application rendered at body size in body weight,
 * with its description in the same type directly beneath it. The screens were
 * correct in structure and read as unfinished, which is exactly what a dead
 * class name does. AuthCard exists for the same reason on the auth screens; this
 * is the same mistake, one layer up, across the rest of the product.
 *
 * The values are the prototype's: 2xl at -0.02em for the title, dropping to xl
 * below 640px, the description at 14px over 1.5 and capped at 640px so a long
 * sentence breaks where it is readable rather than at the width of a 1320px
 * content column, and the actions on the same baseline as the title until the
 * row wraps, after which they go full width.
 */
export function PageHeader({
  eyebrow,
  title,
  description,
  actions,
}: PageHeaderProps) {
  return (
    <div className="mb-4 flex flex-wrap items-end justify-between gap-4 sm:mb-6">
      <div className="min-w-0">
        {eyebrow === undefined ? null : (
          <p className="mb-1.5 text-2xs font-bold tracking-[0.12em] text-primary uppercase">
            {eyebrow}
          </p>
        )}

        <h1 className="font-display text-xl tracking-[-0.02em] sm:text-2xl">
          {title}
        </h1>

        {description === undefined ? null : (
          <p className="mt-1 max-w-[640px] text-sm leading-[1.5] text-fg-2">
            {description}
          </p>
        )}
      </div>

      {/*
        Full width once the row has wrapped, as the prototype does below 640px,
        because two buttons stranded on their own line under a heading read as
        left over rather than as the page's actions.
      */}
      {actions === undefined ? null : (
        <div className="flex max-sm:w-full flex-wrap gap-2 [&>*]:max-sm:flex-1">
          {actions}
        </div>
      )}
    </div>
  );
}
