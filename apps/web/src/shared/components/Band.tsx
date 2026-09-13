/**
 * The band scale's own colours, from `--score-*` in tokens.css.
 *
 * The bands are the rubric's words rather than this component's, so the key is
 * matched loosely: a rubric that says "Strong" and one that says "strong" mean
 * the same thing, and a rubric version that introduces a word this build has
 * never seen must still render. An unrecognised band gets the neutral swatch
 * and its own word, which is the honest reading of a scale we do not know.
 */
const swatches: Record<string, { dot: string; text: string }> = {
  strong: { dot: "bg-score-strong", text: "text-success-fg" },
  solid: { dot: "bg-score-solid", text: "text-primary-soft-fg" },
  developing: { dot: "bg-score-developing", text: "text-warning-fg" },
  concern: { dot: "bg-score-concern", text: "text-danger-fg" },
  insufficient: { dot: "bg-score-insufficient", text: "text-fg-3" },
};

const neutral = { dot: "bg-score-insufficient", text: "text-fg-3" };

/**
 * A band, ported from the `.band` block in components.css.
 *
 * A swatch and the band's own word, and the word is not optional. tokens.css
 * says it in a comment over the `--score-*` block and this is the component
 * that has to keep the promise: never colour-only, every band drawn with its
 * name beside it. That is what makes a band legible in greyscale, at any
 * contrast setting, and when read aloud, and it is why this takes the word as
 * its child rather than mapping a value to a colour and hoping a label is
 * somewhere nearby.
 *
 * A square swatch rather than a round one, so it is not mistaken for the status
 * dot the prototype uses for liveness, which is a circle.
 */
export function Band({ band }: { band: string }) {
  const swatch = swatches[band.trim().toLowerCase()] ?? neutral;

  return (
    <span
      className={`inline-flex items-center gap-1.5 text-xs font-semibold ${swatch.text}`}
    >
      <span
        className={`size-2 flex-none rounded-xs ${swatch.dot}`}
        aria-hidden="true"
      />
      {band}
    </span>
  );
}
