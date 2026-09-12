/**
 * The brand mark of a sign-in provider.
 *
 * The providers' own logos, drawn as inline SVG. The first port had a coloured
 * square with the first letter of the label in it, which is a placeholder
 * standing where the one thing on the button people actually recognise should
 * be: nobody reads "Continue with Google", they look for the G.
 *
 * Inline rather than fetched, because the CSP admits no external images and a
 * sign-in button that waits on a network request for its logo is the loading
 * state this screen is trying not to have.
 *
 * Both are each provider's published sign-in mark, used at their own colours
 * and unmodified, which is what their brand guidelines ask of a button that
 * says "continue with" them.
 *
 * One component rather than one per screen, because two screens draw it: the
 * button that starts a sign-in and the emblem on the screen that finishes it.
 * A person who pressed a G and lands on a screen with an M in the middle has
 * been given a reason to doubt where they are, on the one screen where they
 * cannot check.
 */

function GoogleMark({ px }: { px: number }) {
  return (
    <svg viewBox="0 0 48 48" width={px} height={px} aria-hidden="true">
      <path
        fill="#EA4335"
        d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
      />
      <path
        fill="#4285F4"
        d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
      />
      <path
        fill="#FBBC05"
        d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
      />
      <path
        fill="#34A853"
        d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
      />
    </svg>
  );
}

function MicrosoftMark({ px }: { px: number }) {
  return (
    <svg viewBox="0 0 23 23" width={px} height={px} aria-hidden="true">
      <path fill="#F25022" d="M1 1h10v10H1z" />
      <path fill="#7FBA00" d="M12 1h10v10H12z" />
      <path fill="#00A4EF" d="M1 12h10v10H1z" />
      <path fill="#FFB900" d="M12 12h10v10H12z" />
    </svg>
  );
}

const BRAND_MARKS: Record<
  string,
  (props: { px: number }) => React.ReactElement
> = {
  google: GoogleMark,
  microsoft: MicrosoftMark,
};

/**
 * The two places a mark is drawn, at the prototype's values for each.
 *
 * `sm` is `.oauth-btn .provider-mark`: 18px, beside the label on a button.
 * `lg` is the callback screen's `#cb-mark`: a 36px tile with a 10px radius,
 * sitting inside the 76px ring while the sign-in completes. The tile is the
 * surface colour with a hairline border, which is the prototype's treatment
 * for Google (white on a #DADCE0 ring) generalised so it holds in dark mode
 * and for any provider.
 */
export type ProviderMarkSize = "sm" | "lg";

/**
 * A provider this build has never heard of still gets a mark, from the first
 * letter of its label. A hardcoded list that silently omitted one would be the
 * opposite of drawing the buttons from the server's answer.
 */
export function ProviderMark({
  provider,
  size = "sm",
}: {
  provider: { id: string; label: string };
  size?: ProviderMarkSize;
}) {
  const Known = BRAND_MARKS[provider.id];
  const px = size === "lg" ? 20 : 18;
  const letter = (provider.label.trim()[0] ?? "?").toUpperCase();

  // Decorative, and hidden from assistive technology whichever it is: the
  // text beside it already names the provider, and a screen reader announcing
  // the logo as well is worse rather than more informative.
  return (
    <span
      data-provider-mark
      aria-hidden="true"
      className={
        size === "lg"
          ? "grid size-9 flex-none place-items-center rounded-[10px] border border-border bg-surface"
          : "grid size-[18px] flex-none place-items-center"
      }
    >
      {Known ? (
        <Known px={px} />
      ) : (
        <span
          className={
            size === "lg"
              ? "text-[17px] font-extrabold text-fg-2"
              : "grid size-[18px] place-items-center rounded-[4px] bg-surface-2 text-[10px] font-extrabold text-fg-2"
          }
        >
          {letter}
        </span>
      )}
    </span>
  );
}
