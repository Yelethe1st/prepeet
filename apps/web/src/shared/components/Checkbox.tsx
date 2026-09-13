import type { InputHTMLAttributes, Ref } from "react";

export interface CheckboxProps extends Omit<
  InputHTMLAttributes<HTMLInputElement>,
  "type" | "className"
> {
  ref?: Ref<HTMLInputElement>;
}

/**
 * A checkbox, ported from the `.check input` rule in components.css.
 *
 * It exists because there were three conventions in the codebase and one of
 * them was "none": the consent boxes on the prepare screen and the four
 * notification boxes on the profile screen rendered as browser defaults, which
 * in a dark theme means a light grey square in the operating system's accent
 * colour. On a page whose accent is reef teal, the only blue on the screen was
 * the checkbox somebody had to tick.
 *
 * The rule itself is in theme.css rather than in utilities here, and that is
 * not a style preference. The tick is a background image whose data URI is full
 * of spaces and quotes, and Tailwind's arbitrary-value syntax carries neither:
 * written as a utility the class parsed, emitted nothing, and the box rendered
 * as a solid teal fill with no tick in it. Silent, in exactly the way an
 * unrecognised utility always is.
 *
 * `accent-primary` is not enough on its own either. It colours the tick's box
 * in browsers that honour it and does nothing to the size, the radius or the
 * border, so a form using it is still three sizes of checkbox depending on the
 * platform underneath.
 *
 * No label prop. The label is the caller's, because the two call sites need
 * different shapes: a single line, and a title with a hint beneath it. Both put
 * this inside their own `<label>`, which is what makes the text clickable.
 */
export function Checkbox({ ref, ...props }: CheckboxProps) {
  return <input {...props} ref={ref} type="checkbox" className="checkbox" />;
}
