import { Check } from "lucide-react";

import { Icon } from "@/shared/components";

/**
 * The wizard's progress, ported from the `.stepper` block in components.css.
 *
 * It replaced an inline run of text — "1. Role 2. Interview shape 3. …" — which
 * carried the same information and none of the shape: nothing said how far
 * through you were, a finished step looked like an unreached one, and there was
 * no way back to a step except pressing Back until you arrived.
 *
 * # Backwards only
 *
 * A step already answered is a step somebody may return to, and the prototype
 * makes each one a button for exactly that reason: walking back four times to
 * change a role is the friction a stepper exists to remove. Forward is the one
 * direction it must not offer. Step four has not been validated while you are
 * on step one, and jumping there would skip the check step three exists to
 * make, so an unreached step is disabled rather than hidden: hiding it would
 * lose the shape of what is still to come, which is the other half of what this
 * is for.
 *
 * The dot carries a tick once a step is done and its number until then, and the
 * rule between two dots fills in behind you. None of that is the only signal:
 * the current step is `aria-current`, and a reached step is a button while an
 * unreached one is disabled, so the state is in the semantics before it is in
 * the colour.
 */
export function Stepper({
  steps,
  current,
  furthest,
  onGoTo,
}: {
  steps: readonly string[];
  /** The step being shown, from one. */
  current: number;
  /**
   * The furthest step reached, from one. Everything up to it is answered and
   * may be returned to; everything past it has not been validated.
   */
  furthest: number;
  onGoTo: (step: number) => void;
}) {
  return (
    <nav
      aria-label="Setup progress"
      className="mb-5 rounded-lg border border-border bg-surface-2 px-[18px] py-3.5"
    >
      <ol className="flex">
        {steps.map((label, index) => {
          const number = index + 1;
          const done = number < current;
          const active = number === current;
          const reachable = number <= furthest;

          return (
            <li
              key={label}
              aria-current={active ? "step" : undefined}
              className="relative flex min-w-0 flex-1 items-center gap-2.5"
            >
              {/*
                The rule between this dot and the one before it, drawn by the
                later item so it can take the earlier one's state. Ordered
                first so it sits to the left of its own dot.
              */}
              {index > 0 && (
                <span
                  aria-hidden="true"
                  className={`order-first mx-2.5 h-0.5 min-w-3 flex-1 ${
                    number <= current ? "bg-primary" : "bg-border"
                  }`}
                />
              )}

              <button
                type="button"
                disabled={!reachable || active}
                onClick={() => onGoTo(number)}
                className="flex min-w-0 items-center gap-2.5 disabled:cursor-default"
              >
                {/*
                  The number is in the dot and nowhere else. It was in the
                  label as well, so every step read "11. Role". The dot is
                  hidden from assistive technology and the count is said in
                  words beside it instead, because "1" read aloud before a
                  step name is a digit with no job.
                */}
                <span
                  aria-hidden="true"
                  className={[
                    "grid size-7 flex-none place-items-center rounded-full border-2 text-xs font-bold",
                    done
                      ? "border-primary bg-primary text-primary-fg"
                      : active
                        ? "border-primary bg-surface text-primary"
                        : "border-border-strong bg-surface text-fg-3",
                  ].join(" ")}
                >
                  {done ? <Icon glyph={Check} size="sm" /> : number}
                </span>
                <span
                  className={[
                    "truncate text-xs font-semibold",
                    // The label is hidden below 640px for every step but the
                    // one you are on, as the prototype hides it: six labels on
                    // a phone is six truncations and no information.
                    active
                      ? "text-fg"
                      : "text-fg-3 max-sm:hidden " + (done ? "text-fg-2" : ""),
                  ].join(" ")}
                >
                  <span className="sr-only">Step {number}: </span>
                  {label}
                </span>
              </button>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
