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

import { fetchPlans, type PlanVersion } from "./api";

/**
 * The workspace's interview plans.
 *
 * A plan decides what a campaign's candidates are asked, so this screen has to
 * answer two questions a version list usually does not: which of these is
 * actually in use, and which are not this workspace's to change.
 *
 * The platform's templates are shown rather than hidden. They are what a new
 * workspace starts from, and a library that hid them would be empty for
 * exactly the people who most need something to copy. They are marked, because
 * showing them unmarked invites somebody to edit one and be refused for
 * reasons they cannot see.
 */

/** The lifecycle, in words a person reads rather than a status value. */
const STATUS: Record<string, string> = {
  draft: "Draft, not in use",
  validating: "Waiting for a colleague to look at it",
  approved: "Approved, not yet published",
  published: "In use for new campaigns",
  deprecated: "Retired, kept for the record",
};

export function PlanLibraryScreen({
  onEdit,
}: {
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

  const plans = library.data;
  const own = plans.filter((plan) => !plan.template);
  const templates = plans.filter((plan) => plan.template);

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
          <ul className="space-y-2">
            {own.map((plan) => (
              <PlanRow key={plan.plan_id} plan={plan} onEdit={onEdit} />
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
        <ul className="space-y-2">
          {templates.map((plan) => (
            <PlanRow key={plan.plan_id} plan={plan} onEdit={onEdit} />
          ))}
        </ul>
      </section>
    </div>
  );
}

function PlanRow({
  plan,
  onEdit,
}: {
  plan: PlanVersion;
  onEdit?: (plan: PlanVersion) => void;
}) {
  return (
    <li className="flex flex-wrap items-baseline justify-between gap-3 rounded-lg border border-border bg-surface p-4">
      <div className="min-w-0">
        <p className="font-medium">{plan.reference}</p>
        <p className="mt-1 text-sm text-fg-2">
          Version {plan.version} &middot; {STATUS[plan.status] ?? plan.status}
        </p>
        <p className="mt-1 font-mono text-2xs text-fg-3">
          <span className="select-all">{plan.digest}</span>
        </p>
      </div>
      <Button type="button" onClick={() => onEdit?.(plan)}>
        {plan.template ? "Start from this" : "New version"}
      </Button>
    </li>
  );
}
