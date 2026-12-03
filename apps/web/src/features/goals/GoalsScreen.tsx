"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Flag } from "lucide-react";

import { listGoals, setGoalStatus, type GoalProgress } from "@/lib/api/goals";
import { Button, ButtonLink } from "@/shared/components";
import {
  EmptyState,
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
} from "@/shared/states";

/**
 * The candidate's own goals (PRG-03's missing surface, PRC-04's second box).
 *
 * Everything here is derived from evidence the candidate produced, and
 * nothing on this screen counts what they did not do. There is no due
 * date and no chart of gaps, because the domain has no field for one and
 * this screen must not invent what the data refuses to store. The weekly
 * cadence is CadenceCard's, beside this list on the goals page.
 *
 * The two states worth reading carefully are the quiet ones. A goal nobody
 * has measured says so with its reason, rather than showing the lowest
 * band; and a goal whose scale changed says it is incomparable rather than
 * silently starting again.
 */
export function GoalsScreen() {
  const goals = useQuery({ queryKey: ["goals"], queryFn: listGoals });
  const client = useQueryClient();
  const status = useMutation({
    mutationFn: ({
      id,
      next,
    }: {
      id: string;
      next: "active" | "paused" | "retired";
    }) => setGoalStatus(id, next),
    onSuccess: () => client.invalidateQueries({ queryKey: ["goals"] }),
  });

  if (goals.isPending) {
    return (
      <LoadingSurface label="Loading your goals">
        <SkeletonBlock className="h-[120px]" />
        <SkeletonBlock className="h-[120px]" />
      </LoadingSurface>
    );
  }
  if (goals.error) {
    return (
      <ErrorState
        what="Your goals could not be loaded"
        safe="Your goals and everything they have earned are stored and unchanged; only this view failed."
        action={
          <Button variant="secondary" onClick={() => void goals.refetch()}>
            Try again
          </Button>
        }
        reference="no request id"
      />
    );
  }
  if (goals.data.length === 0) {
    return (
      <EmptyState
        title="You have not set a goal yet"
        icon={Flag}
        action={
          // /practice, not /workspace. The latter is not a route: there is
          // /workspace/members and /workspace/settings and nothing above
          // either, so the single action on this screen was a 404. The copy
          // below says a goal comes from a session, which is where it goes.
          <ButtonLink variant="secondary" href="/practice">
            Back to your sessions
          </ButtonLink>
        }
      >
        <p>
          A goal comes from something you have already been shown: a drill on
          your delivery page, or a competency your results said too little
          about. It then tracks itself from your own sessions, so there is
          nothing to update by hand.
        </p>
      </EmptyState>
    );
  }

  const active = goals.data.filter((one) => one.goal.status === "active");
  const resting = goals.data.filter((one) => one.goal.status !== "active");

  return (
    <div className="space-y-6">
      <ul className="space-y-3" data-testid="active-goals">
        {active.map((progress) => (
          <li key={progress.goal.id}>
            <GoalCard
              progress={progress}
              onStatus={(next) => status.mutate({ id: progress.goal.id, next })}
            />
          </li>
        ))}
      </ul>
      {resting.length > 0 && (
        <section aria-labelledby="resting-heading">
          <h2 id="resting-heading" className="text-sm font-semibold text-fg-2">
            Paused and finished
          </h2>
          {/*
            Paused is not failed and retired is not lost. Both keep
            everything they earned, and a goal somebody stepped away from
            should read as exactly that.
          */}
          <ul className="mt-3 space-y-3" data-testid="resting-goals">
            {resting.map((progress) => (
              <li key={progress.goal.id}>
                <GoalCard
                  progress={progress}
                  onStatus={(next) =>
                    status.mutate({ id: progress.goal.id, next })
                  }
                />
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

function GoalCard({
  progress,
  onStatus,
}: {
  progress: GoalProgress;
  onStatus: (next: "active" | "paused" | "retired") => void;
}) {
  const { goal } = progress;
  return (
    <div
      className="rounded-lg border border-border bg-surface p-4"
      data-testid={`goal-${goal.id}`}
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{titleOf(goal.subject_id)}</span>
        <span className="rounded-full border border-border px-2 py-0.5 text-xs">
          {subjectLabel(goal.subject)}
        </span>
        <span className="text-xs text-fg-3">aiming for {goal.target_band}</span>
        {goal.origin === "drill" && goal.origin_reference && (
          <span className="text-xs text-fg-3" data-testid={`from-${goal.id}`}>
            from the {titleOf(goal.origin_reference)} drill
          </span>
        )}
      </div>

      <p className="mt-2 text-sm" data-testid={`state-${goal.id}`}>
        {standing(progress)}
      </p>

      {progress.milestones.length > 0 && (
        <ul
          className="mt-2 flex flex-wrap gap-2"
          data-testid={`milestones-${goal.id}`}
        >
          {progress.milestones.map((milestone) => (
            <li
              key={milestone.band}
              className="rounded-full bg-accent-soft px-3 py-0.5 text-xs"
            >
              reached {milestone.band} on{" "}
              {new Date(milestone.reached_at).toLocaleDateString()}
            </li>
          ))}
        </ul>
      )}

      <p className="mt-2 font-mono text-xs text-fg-3">
        measured against {goal.rubric_reference}
      </p>

      <div className="mt-3 flex gap-2">
        {goal.status === "active" && (
          <Button
            variant="secondary"
            size="sm"
            onClick={() => onStatus("paused")}
            data-testid={`pause-${goal.id}`}
          >
            Pause
          </Button>
        )}
        {goal.status === "paused" && (
          <Button
            variant="secondary"
            size="sm"
            onClick={() => onStatus("active")}
            data-testid={`resume-${goal.id}`}
          >
            Pick it up again
          </Button>
        )}
        {goal.status !== "retired" && (
          <Button
            variant="secondary"
            size="sm"
            onClick={() => onStatus("retired")}
            data-testid={`retire-${goal.id}`}
          >
            I am done with this
          </Button>
        )}
      </div>
    </div>
  );
}

/**
 * What a goal's evidence currently says, in a sentence.
 *
 * The silences are the point. A subject nobody has measured says so and
 * says why; one whose scale moved says the readings are not comparable
 * rather than showing a number that means something else now.
 */
function standing(progress: GoalProgress): string {
  const subject = titleOf(progress.goal.subject_id);
  switch (progress.state) {
    case "reached":
      return `Your own sessions put ${subject} at ${progress.current_band}, which is what you were aiming for. It keeps tracking.`;
    case "in_progress":
      return `Your own sessions currently put ${subject} at ${progress.current_band}.`;
    case "incomparable":
      return `${subject} has been measured, but not on the scale this goal was set against, so the readings cannot be compared. Setting a new goal starts from the current scale.`;
    default:
      return notStarted(subject, progress.reason);
  }
}

function notStarted(subject: string, reason: string | undefined): string {
  switch (reason) {
    case "not_assessed":
      return `${subject} has come up, but no session has produced enough to place it yet. Nothing here is a low result.`;
    case "never_observed":
      return `No session has measured ${subject} yet. Practising is what starts this moving.`;
    default:
      return `Nothing has measured ${subject} yet.`;
  }
}

function subjectLabel(subject: string): string {
  return subject === "delivery_dimension" ? "delivery" : "competency";
}

/** A snake_case or hyphenated identifier as a human title. */
function titleOf(id: string): string {
  const words = id.replaceAll("_", " ").replaceAll("-", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}
