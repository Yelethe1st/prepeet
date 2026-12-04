"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
  getConfidence,
  rateConfidence,
  type ConfidencePhase,
  type SessionConfidence,
} from "./api";

/**
 * The optional confidence self-rating (PRG-06's eighth box).
 *
 * The product's rule is that confidence is collected only as the
 * candidate's own pre- and post-session rating and never inferred from
 * delivery or media. This is that collection. No prototype screen draws it,
 * so it is the plainest control that does the job: five choices, saved the
 * moment one is made, changeable, and labelled as optional and unjudged.
 *
 * On the way out it shows the candidate's two answers side by side and
 * computes nothing from them. Comparing the two is the candidate's to do;
 * a difference or an arrow would be the system reading something into a
 * feeling, which is the inference the rule exists to prevent.
 *
 * If the ratings cannot be read, it renders nothing. An optional question
 * is not worth an error on the prepare or completion screen.
 */
export function ConfidenceCheck({
  sessionId,
  phase,
}: {
  sessionId: string;
  phase: ConfidencePhase;
}) {
  const client = useQueryClient();
  const key = ["confidence", sessionId];
  const confidence = useQuery({
    queryKey: key,
    queryFn: () => getConfidence(sessionId),
  });
  const rate = useMutation({
    mutationFn: (rating: number) => rateConfidence(sessionId, phase, rating),
    onSuccess: (answer) => client.setQueryData(key, answer),
  });

  if (confidence.isPending || confidence.error) {
    return null;
  }
  const given = confidence.data[phase]?.rating;
  const question =
    phase === "before"
      ? "How confident do you feel going in?"
      : "How confident do you feel now?";

  return (
    <fieldset className="rounded-lg border border-border bg-surface p-4">
      <legend className="px-1 text-sm font-semibold">{question}</legend>
      <p className="text-xs text-fg-3">
        Optional. Only you see this, and it is never used to judge your answers.
      </p>
      {/* Wraps rather than overflowing: at 320px the two end labels and
          five choices are a few pixels wider than the card (A11Y-07). */}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <span aria-hidden="true" className="text-xs text-fg-3">
          Not at all
        </span>
        {[1, 2, 3, 4, 5].map((rating) => (
          <label
            key={rating}
            className="grid size-9 cursor-pointer place-items-center rounded-md border border-border text-sm has-[:checked]:border-primary has-[:checked]:bg-primary-soft has-[:checked]:text-primary-soft-fg has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-primary"
          >
            <input
              type="radio"
              name={`confidence-${sessionId}-${phase}`}
              value={rating}
              aria-label={String(rating)}
              className="sr-only"
              checked={given === rating}
              disabled={rate.isPending}
              onChange={() => rate.mutate(rating)}
            />
            <span aria-hidden="true">{rating}</span>
          </label>
        ))}
        <span aria-hidden="true" className="text-xs text-fg-3">
          Very
        </span>
      </div>
      <p role="status" className="mt-2 min-h-4 text-xs text-fg-2">
        {rate.isError
          ? "That answer was not saved. Choose again to retry."
          : rate.isSuccess
            ? "Saved. You can change it at any time."
            : ""}
      </p>
      {phase === "after" && <Pair confidence={confidence.data} />}
    </fieldset>
  );
}

/** Both answers, as given, with nothing computed from them. */
function Pair({ confidence }: { confidence: SessionConfidence }) {
  const before = confidence.before?.rating;
  const after = confidence.after?.rating;
  if (before === undefined || after === undefined) {
    return null;
  }
  return (
    <p className="mt-1 text-sm" data-testid="confidence-pair">
      You said {before} before the session and {after} after.
    </p>
  );
}
