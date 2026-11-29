import Link from "next/link";
import type { ButtonHTMLAttributes, Ref, ReactNode } from "react";

/**
 * The button variants the prototype defines in components.css.
 *
 * A union rather than a free string, so a typo is a compile error instead of a
 * button that silently renders unstyled.
 */
export type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";
export type ButtonSize = "sm" | "md" | "lg";

export interface ButtonProps extends Omit<
  ButtonHTMLAttributes<HTMLButtonElement>,
  "className"
> {
  /**
   * React 19 ref-as-prop, reaching the underlying button. Exists because the
   * prepare screen moves focus to "the one thing blocking start", and a
   * focus target the design system cannot name is a focus that goes nowhere.
   */
  ref?: Ref<HTMLButtonElement>;
  variant?: ButtonVariant;
  size?: ButtonSize;
  /** Fills the width of its container, as the sign-in button does. */
  block?: boolean;
  /**
   * Where the label sits. Centred by default, as `.btn` sets it.
   *
   * `start` is the prototype's `.oauth-btn`, which left-aligns its content and
   * widens the gap to 12px so the provider marks line up down the column and
   * the three labels start at the same x. Centred, each label floats at a
   * different offset and the row reads as three unrelated buttons.
   */
  align?: "center" | "start";
  /**
   * Shows the button as working and prevents a second submission.
   *
   * Separate from `disabled` because they mean different things to a person: a
   * disabled button is one they may not use, and a busy one is a request they
   * already made. They also need different announcements.
   */
  busy?: boolean;
  /** What to say while busy. Defaults to the button's own label. */
  busyLabel?: string;
  children: ReactNode;
}

/**
 * The values are the prototype's, by way of the tokens Tailwind is configured
 * from: `bg-primary` resolves through `--primary`, so a change to the palette in
 * tokens.css arrives here without this file being touched.
 *
 * A label may wrap. It used to be held on one line, which at 320px with text
 * at 200% made "Start a practice interview" 364px wide and scrolled the page
 * sideways, the reflow failure WCAG 1.4.10 names. A label that fits is still
 * one line; one that does not wraps, centred, rather than leaving the viewport.
 */
const base =
  "inline-flex items-center gap-2 font-semibold leading-none text-center " +
  "transition-colors disabled:cursor-not-allowed disabled:opacity-60";

const variants: Record<ButtonVariant, string> = {
  primary: "bg-primary text-primary-fg hover:bg-primary-hover",
  secondary:
    "bg-surface text-fg border border-border-strong shadow-xs hover:bg-surface-2",
  ghost: "bg-transparent text-fg-2 hover:bg-surface-3 hover:text-fg",
  danger: "bg-danger text-primary-fg hover:bg-danger-hover",
};

/**
 * Height, padding, type size and radius per size, as `.btn`, `.btn-sm` and
 * `.btn-lg` set them. The radius is part of the size and had been fixed at
 * `--r-md` for all three: the prototype's large button is `--r-lg`, which is
 * what makes a 48px call to action read as one rather than as a tall version
 * of the default.
 */
const sizes: Record<ButtonSize, string> = {
  sm: "min-h-8 rounded-sm px-3 text-xs",
  md: "min-h-10 rounded-md px-4 text-sm",
  lg: "min-h-12 rounded-lg px-[22px] text-base",
};

/**
 * A button, ported from the `.btn` block in the prototype.
 *
 * Its one behaviour beyond styling is the busy state, which exists because a
 * form that can be submitted twice will be. Double submission of a login is
 * harmless; of an interview start it is a second billed session.
 */
export function Button({
  variant = "primary",
  size = "md",
  block = false,
  align = "center",
  busy = false,
  busyLabel,
  disabled,
  children,
  type = "button",
  ...rest
}: ButtonProps) {
  return (
    <button
      {...rest}
      type={type}
      className={[
        base,
        variants[variant],
        sizes[size],
        align === "start" ? "justify-start gap-3" : "justify-center",
        block ? "w-full" : "",
      ]
        .filter(Boolean)
        .join(" ")}
      // Disabled while busy so the second click does nothing, and announced as
      // busy so somebody using a screen reader knows why nothing happened.
      disabled={disabled === true || busy}
      aria-busy={busy ? true : undefined}
    >
      {busy && busyLabel ? busyLabel : children}
    </button>
  );
}

/**
 * A link dressed as a button, for a primary action that is a navigation.
 *
 * The prototype puts its `.btn` class on anchors exactly this way. A separate
 * component rather than an `as` prop on Button, because a button that submits
 * and a link that navigates differ in every way assistive technology cares
 * about, and one component pretending to be both hides which one it is.
 *
 * # Which element it renders
 *
 * A route inside the application goes through next/link, so pressing it is a
 * client navigation rather than a full document load. That matters more here
 * than it sounds: the screens this replaced were written as `<Link>` with the
 * prototype's `.btn` class on them, and swapping them for a plain anchor would
 * have fixed their appearance by making every one of them reload the page.
 *
 * Anything else keeps the plain anchor. An absolute URL is another origin, and
 * a bare fragment is a scroll within the page somebody is already on: routing
 * either through the router would be a navigation where none was asked for.
 */
export function ButtonLink({
  variant = "primary",
  size = "md",
  block = false,
  align = "center",
  children,
  ...rest
}: {
  variant?: ButtonVariant;
  size?: ButtonSize;
  block?: boolean;
  align?: "center" | "start";
  children: React.ReactNode;
} & React.AnchorHTMLAttributes<HTMLAnchorElement>) {
  const className = [
    base,
    variants[variant],
    sizes[size],
    align === "start" ? "justify-start gap-3" : "justify-center",
    block ? "w-full" : "",
  ]
    .filter(Boolean)
    .join(" ");

  const internal = rest.href !== undefined && rest.href.startsWith("/");

  if (internal) {
    const { href, ...anchor } = rest;
    return (
      <Link {...anchor} href={href as string} className={className}>
        {children}
      </Link>
    );
  }

  return (
    <a {...rest} className={className}>
      {children}
    </a>
  );
}
