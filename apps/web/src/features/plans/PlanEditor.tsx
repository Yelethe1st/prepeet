"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";

import { ApiError } from "@/lib/api/client";
import { Button } from "@/shared/components";

import { draftPlan, reviewPlan, type PlanFinding, type PlanReview } from "./api";
import {
  editableNumbers,
  nextVersion,
  requiredFallbacks,
  withFallback,
  withNumber,
  type PlanBody,
} from "./document";

/**
 * Authoring an interview plan.
 *
 * The screen with the largest gap between how ordinary it looks and what it
 * does. These are a dozen numbers in a form, and changing one decides what
 * every future candidate on this plan is asked. Worse, the consequence is
 * invisible in the document: a stage taking three competencies looks identical
 * whether the roles it serves hold three or four.
 *
 * So the review is not a validation panel that appears when something is
 * wrong. It is the other half of the screen, present from the first render,
 * saying what this plan would do to the people who sit it. An author should be
 * able to answer "who does this shortchange" without saving anything.
 *
 * Two kinds of finding, rendered differently on purpose. A violation is a
 * refusal and says so. An observation is the author's own trade-off and must
 * not look like an error, because a plan is time-bounded and covering
 * everything may not fit: dressing that as a mistake would push somebody into
 * "fixing" a decision they were entitled to make.
 */

export function PlanEditor({
  reference,
  startingBody,
  startingVersion,
  onDrafted,
}: {
  reference: string;
  startingBody: PlanBody;
  startingVersion: string;
  onDrafted?: (planId: string) => void;
}) {
  const [body, setBody] = useState<PlanBody>(startingBody);
  const [version, setVersion] = useState(() => nextVersion(startingVersion));
  const [settled, setSettled] = useState<PlanBody>(startingBody);

  // The review runs against a body that has stopped moving. Reviewing every
  // keystroke would send a request per character and show an answer about a
  // half-typed number, which reads as the plan flickering between valid and
  // not.
  useEffect(() => {
    const timer = setTimeout(() => setSettled(body), 400);
    return () => clearTimeout(timer);
  }, [body]);

  const review = useQuery({
    queryKey: ["plan-review", settled],
    queryFn: () => reviewPlan(settled),
    // Never cached: the answer depends on the catalogue as it stands now, and
    // a stale review would describe a plan against roles that have moved.
    gcTime: 0,
    staleTime: 0,
  });

  const draft = useMutation({
    mutationFn: () =>
      draftPlan({
        reference,
        version,
        schema_version: body.schema_version,
        body,
      }),
    onSuccess: (created) => onDrafted?.(created.plan_id),
  });

  const numbers = useMemo(() => editableNumbers(body), [body]);
  const fallbacks = useMemo(() => requiredFallbacks(body), [body]);
  const blocked = review.data?.blocked ?? false;

  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_22rem]">
      <div className="space-y-6">
        <section aria-labelledby="plan-numbers" className="space-y-4">
          <h2 id="plan-numbers" className="text-base font-semibold">
            What this interview does
          </h2>
          {numbers.map((field) => (
            <label key={field.path} className="block space-y-1">
              <span className="text-sm font-medium">{field.label}</span>
              <input
                type="number"
                className="w-32 rounded-md border border-border-strong bg-surface px-2 py-1.5 text-sm"
                value={field.value}
                min={field.min}
                max={field.max}
                onChange={(event) =>
                  setBody((current) =>
                    withNumber(
                      current,
                      field.path,
                      Number(event.target.value),
                    ),
                  )
                }
              />
              <span className="block text-2xs text-fg-3">{field.help}</span>
            </label>
          ))}
        </section>

        <section aria-labelledby="plan-fallbacks" className="space-y-3">
          <h2 id="plan-fallbacks" className="text-base font-semibold">
            What the interviewer says when the model does not answer
          </h2>
          <p className="text-sm text-fg-2">
            These are spoken as written. Two of them saying the same thing means
            a candidate hears one question twice and the record shows two
            different things covered.
          </p>
          {fallbacks.map((name) => (
            <label key={name} className="block space-y-1">
              <span className="text-sm font-medium">{name}</span>
              <textarea
                className="w-full rounded-md border border-border-strong bg-surface p-2 text-sm"
                rows={2}
                value={body.fallback_templates[name] ?? ""}
                onChange={(event) =>
                  setBody((current) =>
                    withFallback(current, name, event.target.value),
                  )
                }
              />
            </label>
          ))}
        </section>

        <section aria-labelledby="plan-version" className="space-y-3">
          <h2 id="plan-version" className="text-base font-semibold">
            Save as a new version
          </h2>
          <p className="text-sm text-fg-2">
            A published plan is never edited. Saving writes a new version of{" "}
            <span className="font-mono">{reference}</span>, and the sessions
            already running keep the version they started on.
          </p>
          <label className="block space-y-1">
            <span className="text-sm font-medium">Version</span>
            <input
              className="w-40 rounded-md border border-border-strong bg-surface px-2 py-1.5 text-sm"
              value={version}
              onChange={(event) => setVersion(event.target.value)}
            />
          </label>
          <Button
            type="button"
            disabled={blocked || draft.isPending}
            onClick={() => draft.mutate()}
          >
            {draft.isPending ? "Saving" : "Save this version"}
          </Button>
          {blocked ? (
            <p className="text-sm text-fg-2">
              This cannot be saved while it would not offer every candidate the
              same interview. The findings say who.
            </p>
          ) : null}
          {draft.isError ? (
            <p role="alert" className="text-sm text-danger-fg">
              {draft.error instanceof ApiError
                ? draft.error.message
                : "That could not be saved."}
            </p>
          ) : null}
        </section>
      </div>

      <ReviewPanel
        review={review.data}
        loading={review.isPending}
        failed={review.isError}
      />
    </div>
  );
}

/**
 * What this plan would do, beside the plan.
 *
 * Present from the first render rather than appearing when something is wrong,
 * because "nothing is shown" and "nothing is wrong" have to stay
 * distinguishable. A panel that only appears on failure teaches an author that
 * silence means approval, which is exactly the reading this screen cannot
 * afford.
 */
function ReviewPanel({
  review,
  loading,
  failed,
}: {
  review: PlanReview | undefined;
  loading: boolean;
  failed: boolean;
}) {
  return (
    <aside
      aria-label="What this plan would do"
      className="h-fit space-y-4 rounded-lg border border-border bg-surface p-4"
    >
      <h2 className="text-base font-semibold">What this plan would do</h2>

      {loading ? (
        <p role="status" className="text-sm text-fg-2">
          Working out what this plan would ask.
        </p>
      ) : null}

      {failed ? (
        <p role="alert" className="text-sm text-fg-2">
          This could not be checked just now, so nothing here is a statement
          about the plan. Saving is still guarded by the same check on the
          server.
        </p>
      ) : null}

      {review ? (
        <>
          <Reach review={review} />
          {review.findings.length === 0 ? (
            <p className="text-sm text-fg-2">
              Every role this plan serves is offered the same competencies, and
              nothing about it is worth flagging.
            </p>
          ) : (
            <ul className="space-y-3">
              {review.findings.map((finding, index) => (
                <Finding key={`${finding.code}-${index}`} finding={finding} />
              ))}
            </ul>
          )}
        </>
      ) : null}
    </aside>
  );
}

/**
 * How many competencies each role would actually be asked about.
 *
 * The number an author is usually trying to change, and the one the document
 * never shows: `max_items: 3` says nothing about whether a role holds three
 * competencies or five.
 */
function Reach({ review }: { review: PlanReview }) {
  const reach = review.reachable_per_role;
  if (!reach || Object.keys(reach).length === 0) {
    return null;
  }
  const entries = Object.entries(reach).sort(([a], [b]) => a.localeCompare(b));
  return (
    <div className="space-y-1">
      <h3 className="text-sm font-medium">Competencies reached, per role</h3>
      <dl className="text-sm">
        {entries.map(([role, count]) => (
          <div key={role} className="flex justify-between gap-4">
            <dt className="font-mono text-2xs text-fg-2">{role}</dt>
            <dd className="text-fg-2">{count}</dd>
          </div>
        ))}
      </dl>
      {review.budget_fraction !== undefined ? (
        <p className="text-2xs text-fg-3">
          Required questions use {Math.round(review.budget_fraction * 100)}% of
          the time. The rest is room to follow up.
        </p>
      ) : null}
    </div>
  );
}

/**
 * One finding.
 *
 * A violation says it is a refusal. An observation says it is a choice, in
 * those words, because an author who reads a trade-off as an error will
 * "fix" a decision they were entitled to make.
 */
function Finding({ finding }: { finding: PlanFinding }) {
  const refusal = finding.severity === "violation";
  return (
    <li
      className={`rounded-md border p-3 ${
        refusal ? "border-danger-border" : "border-border-subtle"
      }`}
    >
      <p className="text-2xs uppercase tracking-wide text-fg-3">
        {refusal ? "This cannot be saved" : "Your choice to make"}
      </p>
      <p className="mt-1 text-sm text-fg-2">{finding.detail}</p>
      <p className="mt-1 font-mono text-2xs text-fg-3">
        <span className="select-all">{finding.code}</span>
      </p>
    </li>
  );
}
