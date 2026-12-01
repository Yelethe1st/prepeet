"use client";

import { useQuery } from "@tanstack/react-query";

import { getRequirementOutcomes, type SessionRequirementOutcome } from "./api";

/**
 * What this session showed about the requirements the candidate chose for
 * it (PRG-06), read with requirements-judge-1.
 *
 * Not assessable is written as what it is: the session never made room for
 * the requirement, which is a fact about the interview and not about the
 * candidate, so it carries no "not shown" anywhere. Every shown criterion
 * points at the turn that shows it, through the same jump the evidence above
 * uses. Outcomes are recorded just after the evaluation lands, so an entry
 * still being read says so and the list refreshes until it is not.
 */
export function RequirementOutcomes({
  sessionId,
  onJump,
}: {
  sessionId: string;
  onJump: (sequence: number) => void;
}) {
  const outcomes = useQuery({
    queryKey: ["requirement-outcomes", sessionId],
    queryFn: () => getRequirementOutcomes(sessionId),
    refetchInterval: (query) =>
      query.state.data?.some((one) => !one.judged) ? 3_000 : false,
  });

  if (!outcomes.data || outcomes.data.length === 0) {
    return null;
  }
  return (
    <section
      aria-labelledby="requirements-heading"
      className="rounded-lg border border-border bg-surface p-5"
    >
      <h2 id="requirements-heading" className="text-lg font-semibold">
        What you asked this session to look for
      </h2>
      <p className="mt-1 text-sm text-fg-2">
        Read from the transcript by fixed rules, against the version of each
        requirement this session pinned.
      </p>
      <ul className="mt-4 space-y-4">
        {outcomes.data.map((outcome) => (
          <li
            key={outcome.requirement_id}
            data-testid={`requirement-outcome-${outcome.requirement_id}`}
          >
            <OutcomeEntry outcome={outcome} onJump={onJump} />
          </li>
        ))}
      </ul>
    </section>
  );
}

function OutcomeEntry({
  outcome,
  onJump,
}: {
  outcome: SessionRequirementOutcome;
  onJump: (sequence: number) => void;
}) {
  const assessed = outcome.judged && outcome.outcome !== "not_assessable";
  return (
    <div className="rounded-md border border-border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{outcome.intent}</span>
        <span className="rounded-full border border-border px-2 py-0.5 text-xs">
          {headline(outcome)}
        </span>
        <span className="text-xs text-fg-3">version {outcome.version}</span>
      </div>

      {outcome.judged && outcome.outcome === "not_assessable" ? (
        <p className="mt-2 text-sm text-fg-2">
          {outcome.reason === "no_fair_opportunity"
            ? "This session never made room for this, so it says nothing about you either way."
            : "Nothing in this session could be read for this, so it says nothing about you either way."}
        </p>
      ) : null}

      <ul className="mt-2 space-y-1 text-sm">
        {outcome.criteria.map((criterion) => (
          <li key={criterion.id}>
            <span>{criterion.statement}</span>
            {assessed ? (
              <span className="ml-2 text-xs text-fg-3">
                {outcome.demonstrated.includes(criterion.id)
                  ? "shown"
                  : "not shown"}
              </span>
            ) : null}
          </li>
        ))}
      </ul>

      {outcome.evidence.length > 0 ? (
        <div className="mt-2 flex flex-wrap gap-2">
          {outcome.evidence.map((reference) => {
            const sequence = Number(reference.replace("turn:", ""));
            return Number.isFinite(sequence) ? (
              <button
                key={reference}
                type="button"
                className="text-xs font-semibold text-primary underline"
                onClick={() => onJump(sequence)}
              >
                Find turn {sequence} in the transcript
              </button>
            ) : null;
          })}
        </div>
      ) : null}

      {outcome.next_actions.length > 0 ? (
        <ul className="mt-2 list-disc space-y-1 pl-5 text-sm text-fg-2">
          {outcome.next_actions.map((action) => (
            <li key={action}>{action}</li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

function headline(outcome: SessionRequirementOutcome): string {
  if (!outcome.judged) {
    return "still being read";
  }
  switch (outcome.outcome) {
    case "achieved":
      return "shown in this session";
    case "partially_achieved":
      return "partly shown";
    case "not_demonstrated":
      return "not shown this time";
    default:
      return "not assessed";
  }
}
