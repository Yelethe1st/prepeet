import type { ReactNode } from "react";

/**
 * The card every authentication screen puts its content in.
 *
 * This exists because its predecessor did not: login and register used an
 * `auth-card` class that survived the Tailwind conversion as a name with no
 * definition, so the card rendered unstyled — full width, unspaced — and the
 * regenerated visual baselines quietly accepted that as the look. Tailwind
 * emits nothing for a class it does not recognise, and nothing warns.
 *
 * The values are the prototype's `.auth-card`, `.auth-card h1` and `.lead`
 * rules, translated to utilities over the mapped tokens.
 */
export function AuthCard({
  title,
  lead,
  wide,
  children,
}: {
  title: string;
  lead?: string;
  /**
   * The wider card the single-column layout uses.
   *
   * The prototype narrows the card to 420px inside the two-panel layout, where
   * it shares the viewport with the story panel, and widens it to 480px in
   * `.auth-full`, where it has the page to itself. One rule, two values, so it
   * is a property of where the card is rather than of the card.
   */
  wide?: boolean;
  children: ReactNode;
}) {
  return (
    <div
      className={`mx-auto w-full py-8 ${wide ? "max-w-[480px]" : "max-w-[420px]"}`}
    >
      <h1 className="font-display text-2xl tracking-[-0.02em]">{title}</h1>
      {lead ? (
        <p className="mt-1.5 mb-6 text-sm leading-[1.55] text-fg-2">{lead}</p>
      ) : null}
      {children}
    </div>
  );
}
