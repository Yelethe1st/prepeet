"use client";

import { useQuery } from "@tanstack/react-query";

import { ApiError } from "@/lib/api/client";
import { Button } from "@/shared/components";
import {
  EmptyState,
  ErrorState,
  LoadingSurface,
  SkeletonText,
} from "@/shared/states";

import {
  fetchEquivalence,
  type EquivalenceDivergence,
  type EquivalenceStatus,
} from "./api";

/**
 * Whether a campaign offered its candidates the same interview.
 *
 * Opportunity, never outcome. Nothing on this screen describes how anybody
 * answered, and nothing may be derived that looks as though it did: the person
 * reading this is the same person deciding whether to advance a candidate, and
 * a number about opportunity beside a number about quality is read as one
 * number.
 *
 * The status is the server's three values and this screen never collapses them
 * to a pass or a fail. "These candidates were treated differently" and "nobody
 * can tell whether they were" call for opposite responses, and rendering the
 * second as the first would report a campaign nobody measured as a campaign
 * that wronged somebody. Rendering it the other way is worse.
 */

/** The three answers, in words a reviewer reads rather than an enum value. */
const STATUSES: Record<
  EquivalenceStatus,
  { headline: string; detail: string; tone: string }
> = {
  equivalent: {
    headline: "Every candidate was offered the same interview",
    detail:
      "Each candidate who sat this campaign was offered the same required coverage, within the same bounds on follow-up questions. This is about what they were offered, not how they answered.",
    tone: "border-l-4 border-l-success",
  },
  not_equivalent: {
    headline: "Candidates were not offered the same interview",
    detail:
      "The findings below say who, and what caused it. Only the ones caused by the controller or the plan are defects; the rest are unequal opportunity that something recorded a reason for, which makes it explainable and not equal.",
    tone: "border-l-4 border-l-danger",
  },
  indeterminate: {
    headline: "This campaign cannot be assessed for equivalence",
    detail:
      "Not a pass. There is nothing to compare, or the interviews are not comparable to each other, or part of the record could not be read. A report that proves nothing must not be read as a report that everything is fine.",
    tone: "border-l-4 border-l-warning",
  },
};

/**
 * What produced a finding, which is what decides what to do about it.
 *
 * The separation is the reason this screen exists. A reviewer needs to know
 * whether the system shortchanged somebody, whether their connection failed,
 * or whether they chose to stop, because those have three different responses
 * and only the first is something to fix.
 */
const CAUSES: Record<string, { label: string; meaning: string }> = {
  controller_or_plan: {
    label: "The system did not get there",
    meaning:
      "Nothing recorded a reason. This is the only cause that is a defect, and it is the one to act on.",
  },
  technical_incident: {
    label: "A technical failure",
    meaning:
      "A connection, device or provider failure took the opportunity away. Not the candidate's doing, and not evidence about them.",
  },
  candidate_decision: {
    label: "The candidate's own decision",
    meaning:
      "They declined or stopped, which is theirs to decide and is recorded as their choice.",
  },
  incomparable_plans: {
    label: "Different interviews",
    meaning:
      "These candidates sat different plan versions, so there is nothing to compare them within.",
  },
  missing_data: {
    label: "The record could not be read",
    meaning:
      "This interview happened and nothing can be said about what it offered. The gap is shown rather than dropped, because dropping it would make the campaign look more equal than anybody knows it to be.",
  },
};

/** Severity is the order the server sent, made visible rather than inferred. */
function severityOf(index: number, cause: string): string {
  if (cause === "controller_or_plan") return "Act on this";
  if (cause === "missing_data") return "Investigate";
  return `Finding ${index + 1}`;
}

export function EquivalenceScreen({ campaignId }: { campaignId: string }) {
  const report = useQuery({
    queryKey: ["equivalence", campaignId],
    queryFn: () => fetchEquivalence(campaignId),
    // Never served from cache. The report is computed from live state, and a
    // stale one would tell a reviewer a campaign was equivalent after the
    // interview that made it otherwise had already run.
    gcTime: 0,
    staleTime: 0,
  });

  if (report.isPending) {
    return (
      <LoadingSurface label="the equivalence report">
        <SkeletonText />
        <SkeletonText width="75" />
        <SkeletonText width="50" />
      </LoadingSurface>
    );
  }

  if (report.isError) {
    const failure = report.error;
    const denied =
      failure instanceof ApiError &&
      (failure.status === 403 || failure.status === 404);
    return (
      <ErrorState
        what={
          denied
            ? "There is no campaign at that address"
            : "The equivalence report could not be produced"
        }
        safe={
          denied
            ? "You may not have access to this campaign, or it may not exist. Nothing about any candidate has changed."
            : "The interviews and their records are unaffected; only this report failed. It is computed on request, so nothing was left half-written."
        }
        reference={
          failure instanceof ApiError && failure.requestId
            ? failure.requestId
            : "none"
        }
        action={
          denied ? null : (
            <Button type="button" onClick={() => void report.refetch()}>
              Try again
            </Button>
          )
        }
      />
    );
  }

  const {
    status,
    sessions_compared: compared,
    plans,
    divergences,
  } = report.data;
  const words = STATUSES[status];

  return (
    <div className="space-y-6">
      <section
        aria-labelledby="equivalence-status"
        className={`rounded-lg border border-border bg-surface p-4 ${words.tone}`}
      >
        <h2 id="equivalence-status" className="text-base font-semibold">
          {words.headline}
        </h2>
        <p className="mt-2 text-sm text-fg-2">{words.detail}</p>
        <p className="mt-3 text-sm text-fg-3">
          {compared === 0
            ? "No interview in this campaign has begun."
            : `Based on ${compared} interview${compared === 1 ? "" : "s"} that began. A candidate who has not sat down yet is not counted, because they have not been treated unequally.`}
        </p>
      </section>

      {compared === 1 ? (
        <p role="status" className="text-sm text-fg-2">
          Equivalence is a relation between candidates. One interview is
          trivially equal to itself, so there is nothing here to compare it
          against yet.
        </p>
      ) : null}

      {plans && plans.length > 0 ? (
        <section aria-labelledby="equivalence-plans" className="space-y-2">
          <h3 id="equivalence-plans" className="text-sm font-semibold">
            {plans.length === 1
              ? "The interview these candidates sat"
              : `${plans.length} different interviews were run in this campaign`}
          </h3>
          <ul className="space-y-2 text-sm">
            {plans.map((plan) => (
              <li
                key={plan.digest}
                className="rounded-md border border-border-subtle p-3"
              >
                <p className="font-medium">{plan.reference}</p>
                <p className="mt-1 font-mono text-2xs text-fg-3">
                  <span className="select-all">{plan.digest}</span>
                </p>
                <p className="mt-1 text-fg-2">
                  {plan.session_ids.length} interview
                  {plan.session_ids.length === 1 ? "" : "s"}
                </p>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {divergences.length === 0 ? (
        status === "equivalent" ? null : (
          <EmptyState title="No findings to show" action={null}>
            Nothing was found to differ between these interviews, which is not
            the same as their being equal: the status above says what could
            actually be established.
          </EmptyState>
        )
      ) : (
        <section aria-labelledby="equivalence-findings" className="space-y-3">
          <h3 id="equivalence-findings" className="text-sm font-semibold">
            {divergences.length} finding{divergences.length === 1 ? "" : "s"},
            most serious first
          </h3>
          <ul className="space-y-3">
            {divergences.map((divergence, index) => (
              <Finding
                key={`${divergence.reason_code}-${index}`}
                divergence={divergence}
                severity={severityOf(index, divergence.cause)}
              />
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

function Finding({
  divergence,
  severity,
}: {
  divergence: EquivalenceDivergence;
  severity: string;
}) {
  const cause = CAUSES[divergence.cause];
  return (
    <li className="rounded-lg border border-border bg-surface p-4">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <p className="text-sm font-semibold">
          {cause?.label ?? divergence.cause}
        </p>
        <span className="text-2xs uppercase tracking-wide text-fg-3">
          {severity}
        </span>
      </div>
      <p className="mt-2 text-sm text-fg-2">{divergence.explanation}</p>
      {cause ? <p className="mt-2 text-sm text-fg-3">{cause.meaning}</p> : null}

      <dl className="mt-3 grid gap-2 text-2xs text-fg-3 sm:grid-cols-3">
        {divergence.item_id ? (
          <div>
            <dt className="uppercase tracking-wide">Coverage item</dt>
            <dd className="mt-0.5 font-mono text-fg-2">{divergence.item_id}</dd>
          </div>
        ) : null}
        <div>
          <dt className="uppercase tracking-wide">Reason code</dt>
          <dd className="mt-0.5 font-mono text-fg-2">
            <span className="select-all">{divergence.reason_code}</span>
          </dd>
        </div>
        <div>
          <dt className="uppercase tracking-wide">
            Interview{divergence.session_ids.length === 1 ? "" : "s"} affected
          </dt>
          <dd className="mt-0.5 font-mono text-fg-2">
            {divergence.session_ids.length === 0
              ? "none named"
              : divergence.session_ids.map((sessionID) => (
                  <span key={sessionID} className="block select-all">
                    {sessionID}
                  </span>
                ))}
          </dd>
        </div>
      </dl>
    </li>
  );
}
