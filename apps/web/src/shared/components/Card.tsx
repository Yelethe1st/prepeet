import Link from "next/link";
import type { ReactNode } from "react";

/**
 * The tones the prototype gives a card, and there are only three.
 *
 * `plain` is `.card`: a surface with a border and the smallest shadow.
 * `subtle` is `.card-subtle`: the aside treatment, one step back from the page,
 * no shadow. It is what a card uses when it explains rather than reports.
 * `accent` is `.card-accent`: a 3px rule down the left in the primary colour,
 * for the one card on a screen that is the point of the screen.
 *
 * A union rather than a free class, because "which cards are important" is a
 * decision about a screen and not about a call site. Three tones on one screen
 * means nothing is accented.
 */
export type CardTone = "plain" | "subtle" | "accent";

const tones: Record<CardTone, string> = {
  plain: "bg-surface shadow-xs",
  subtle: "bg-surface-2",
  accent: "bg-surface shadow-xs border-l-[3px] border-l-primary",
};

export interface CardProps {
  tone?: CardTone;
  /**
   * Makes the whole card the link, rather than putting a link inside it.
   *
   * The dashboard's recommendation cards are whole-card targets in the
   * prototype (`.card-interactive`), and that is the accessible shape as well
   * as the generous one: a card whose only clickable part is its title is a
   * target people miss, and a div with an onClick is a target a keyboard never
   * reaches at all.
   */
  href?: string;
  children: ReactNode;
}

/**
 * A card, ported from the `.card` block in components.css.
 *
 * This is the prototype's most-used primitive and the port never built it.
 * Every block on a candidate screen is one: the readiness dial, the competency
 * snapshot, each recommendation, the session list, the status legend, every
 * aside. Screens were written with `className="card"`, which Tailwind emits
 * nothing for, so those blocks had no surface, no border and no separation from
 * the page: the reason a dashboard reads as a list of paragraphs.
 *
 * Padding is deliberately not on the card. The prototype separates `.card` from
 * `.card-body` because a card that holds a list wants its rows to reach the
 * border, and one that holds prose does not. Composing the regions says which
 * this is; a `padded` prop would make every call site decide it again.
 */
export function Card({ tone = "plain", href, children }: CardProps) {
  const className = [
    "block rounded-lg border border-border",
    tones[tone],
    href === undefined
      ? ""
      : // `.card-interactive`: the border takes the primary colour and the
        // shadow lifts. No transform, because a card that moves under the
        // pointer is a target that moves under the pointer.
        // `transition` rather than naming the two properties: Tailwind's
        // arbitrary form spells one of them `border-color`, which the colour
        // guard reads as a border-colour utility with no token behind it. The
        // default set already covers both, and it caught this.
        "no-underline transition hover:border-primary-border hover:shadow-md",
  ]
    .filter(Boolean)
    .join(" ");

  if (href === undefined) {
    return <div className={className}>{children}</div>;
  }

  return (
    <Link href={href} className={className}>
      {children}
    </Link>
  );
}

/**
 * The card's own header: a title on the left, anything else on the right,
 * with a rule beneath. `.card-header`.
 *
 * The heading level is the caller's, because only the screen knows what this
 * card sits under. A component that hard-coded `h2` would produce an outline
 * that is right on the screen it was written for and wrong on the next one.
 */
export function CardHeader({ children }: { children: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 border-b border-border px-5 py-4 [&_h2]:text-base [&_h2]:font-semibold [&_h3]:text-base [&_h3]:font-semibold">
      {children}
    </div>
  );
}

/** `.card-body`: 20px all round. */
export function CardBody({ children }: { children: ReactNode }) {
  return <div className="p-5">{children}</div>;
}

/**
 * `.card-footer`: the quieter strip at the bottom, for what follows from the
 * card rather than what is in it. It takes the card's bottom corners, so it
 * must be the last child; anywhere else it paints a rounded edge mid-card.
 */
export function CardFooter({ children }: { children: ReactNode }) {
  return (
    <div className="rounded-b-lg border-t border-border bg-surface-2 px-5 py-3">
      {children}
    </div>
  );
}
