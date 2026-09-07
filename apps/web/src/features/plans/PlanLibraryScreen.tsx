"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { ApiError } from "@/lib/api/client";
import { Button } from "@/shared/components";
import {
  EmptyState,
  ErrorState,
  LoadingSurface,
  SkeletonText,
} from "@/shared/states";

import { advancePlan, fetchPlans, type PlanVersion } from "./api";
import {
  groupByReference,
  STEP_LABELS,
  stepBlockedReason,
  stepsFor,
  type LifecycleStep,
  type PlanGroup,
} from "./library";

/**
 * The workspace's interview plans, and what can be done to each.
 *
 * Two things a version list usually does not have to say, and this one does.
 *
 * Which version is actually in use. The newest version of a plan is not the
 * one candidates are sitting: a reference can carry a published 2.0.0 that
 * every campaign resolves and a draft 2.1.0 somebody is still writing, and
 * showing the newest as "the plan" would tell an administrator their
 * unfinished edit was live.
 *
 * And which of these are not theirs to change. The platform's templates are
 * shown rather than hidden, because they are what a new workspace starts from,
 * and marked rather than shown plainly, because an unmarked one invites
 * somebody to edit it and be refused for reasons they cannot see.
 */

/** The lifecycle, in words a person reads rather than a status value. */
const STATUS: Record<string, string> = {
  draft: "Draft",
  validating: "With a colleague for review",
  approved: "Approved, not yet published",
  published: "In use for new campaigns",
  deprecated: "Retired",
};

export function PlanLibraryScreen({
  viewerId,
  onEdit,
}: {
  viewerId: string;
  onEdit?: (plan: PlanVersion) => void;
}) {
  const library = useQuery({ queryKey: ["plans"], queryFn: fetchPlans });

  if (library.isPending) {
    return (
      <LoadingSurface label="the interview plans">
        <SkeletonText />
        <SkeletonText width="75" />
        <SkeletonText width="50" />
      </LoadingSurface>
    );
  }

  if (library.isError) {
    const failure = library.error;
    return (
      <ErrorState
        what="The plans could not be loaded"
        safe="Campaigns already running are unaffected: each pinned its plan when it opened, and this view is the only thing that failed."
        reference={
          failure instanceof ApiError && failure.requestId
            ? failure.requestId
            : "none"
        }
        action={
          <Button type="button" onClick={() => void library.refetch()}>
            Try again
          </Button>
        }
      />
    );
  }

  const groups = groupByReference(library.data);
  const own = groups.filter((group) => !group.template);
  const templates = groups.filter((group) => group.template);

  return (
    <div className="space-y-8">
      <section aria-labelledby="own-plans" className="space-y-3">
        <h2 id="own-plans" className="text-base font-semibold">
          This workspace&rsquo;s plans
        </h2>
        {own.length === 0 ? (
          <EmptyState title="No plans of your own yet" action={null}>
            Campaigns run the platform&rsquo;s plans until this workspace writes
            one. Start from a template below: a copy of it becomes yours to
            change, and the template stays as it is.
          </EmptyState>
        ) : (
          <ul className="space-y-4">
            {own.map((group) => (
              <PlanCard
                key={group.reference}
                group={group}
                viewerId={viewerId}
                onEdit={onEdit}
              />
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="platform-plans" className="space-y-3">
        <h2 id="platform-plans" className="text-base font-semibold">
          Templates
        </h2>
        <p className="text-sm text-fg-2">
          Maintained by Prepeet and shared by every workspace, so nobody can
          change one. Copying a template starts a plan of your own.
        </p>
        <ul className="space-y-4">
          {templates.map((group) => (
            <PlanCard
              key={group.reference}
              group={group}
              viewerId={viewerId}
              onEdit={onEdit}
            />
          ))}
        </ul>
      </section>
    </div>
  );
}

function PlanCard({
  group,
  viewerId,
  onEdit,
}: {
  group: PlanGroup;
  viewerId: string;
  onEdit?: (plan: PlanVersion) => void;
}) {
  const [showHistory, setShowHistory] = useState(false);
  const headline = group.published ?? group.history[0];
  const superseded = group.history.filter((entry) => entry !== headline);

  return (
    <li className="space-y-4 rounded-lg border border-border bg-surface p-4">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <div className="min-w-0">
          <p className="font-medium">{group.reference}</p>
          {group.published ? (
            <p className="mt-1 text-sm text-fg-2">
              Version {group.published.version} is what new campaigns use.
            </p>
          ) : (
            <p className="mt-1 text-sm text-fg-2">
              Never published. No campaign can use this yet.
            </p>
          )}
        </div>
        {headline ? (
          <Button type="button" onClick={() => onEdit?.(headline)}>
            {group.template ? "Start from this" : "New version"}
          </Button>
        ) : null}
      </div>

      {group.inProgress.length > 0 ? (
        <div className="space-y-2">
          <h3 className="text-sm font-medium">In progress</h3>
          <ul className="space-y-2">
            {group.inProgress.map((entry) => (
              <VersionRow
                key={entry.plan_id}
                version={entry}
                viewerId={viewerId}
              />
            ))}
          </ul>
        </div>
      ) : null}

      {group.published ? (
        <ul className="space-y-2">
          <VersionRow version={group.published} viewerId={viewerId} />
        </ul>
      ) : null}

      {superseded.length > 0 ? (
        <div>
          <button
            type="button"
            className="text-sm underline"
            aria-expanded={showHistory}
            onClick={() => setShowHistory((open) => !open)}
          >
            {showHistory ? "Hide" : "Show"} every version (
            {group.history.length})
          </button>
          {showHistory ? (
            <ul className="mt-2 space-y-2">
              {group.history.map((entry) => (
                <VersionRow
                  key={`history-${entry.plan_id}`}
                  version={entry}
                  viewerId={viewerId}
                  readOnly
                />
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
    </li>
  );
}

/**
 * One version, with the one step it can take.
 *
 * Only the step the server would accept. Offering a button that is refused
 * teaches somebody that the buttons are suggestions, and the refusal they meet
 * says nothing they could have known beforehand.
 */
function VersionRow({
  version,
  viewerId,
  readOnly,
}: {
  version: PlanVersion;
  viewerId: string;
  readOnly?: boolean;
}) {
  const client = useQueryClient();
  const advance = useMutation({
    mutationFn: (step: LifecycleStep) => advancePlan(version.plan_id, step),
    onSuccess: () => client.invalidateQueries({ queryKey: ["plans"] }),
  });

  const steps = readOnly ? [] : stepsFor(version, viewerId);
  const blocked = readOnly ? null : stepBlockedReason(version, viewerId);

  return (
    <li className="rounded-md border border-border-subtle p-3">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <div className="min-w-0">
          <p className="text-sm">
            <span className="font-medium">Version {version.version}</span>
            <span className="text-fg-2">
              {" "}
              &middot; {STATUS[version.status] ?? version.status}
            </span>
          </p>
          <p className="mt-1 font-mono text-2xs text-fg-3">
            <span className="select-all">{version.digest}</span>
          </p>
        </div>
        {steps.map((step) => (
          <Button
            key={step}
            type="button"
            disabled={advance.isPending}
            onClick={() => advance.mutate(step)}
          >
            {STEP_LABELS[step].action}
          </Button>
        ))}
      </div>

      {steps.map((step) => (
        <p key={`${step}-effect`} className="mt-2 text-2xs text-fg-3">
          {STEP_LABELS[step].effect}
        </p>
      ))}

      {blocked ? <p className="mt-2 text-2xs text-fg-3">{blocked}</p> : null}

      {advance.isError ? (
        <p role="alert" className="mt-2 text-sm text-danger-fg">
          {advance.error instanceof ApiError
            ? advance.error.message
            : "That could not be done."}
        </p>
      ) : null}
    </li>
  );
}
