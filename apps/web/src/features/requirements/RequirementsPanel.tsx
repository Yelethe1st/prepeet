"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { ApiError } from "@/lib/api/client";
import {
  createRequirement,
  eraseRequirement,
  listRequirementMetrics,
  listRequirements,
  setRequirementStatus,
  type PersonalRequirement,
  type RequirementMetric,
} from "@/lib/api/requirements";
import { Button } from "@/shared/components";

import { RequirementProgress } from "./RequirementProgress";

/**
 * The candidate's personal requirements (PRG-06): what they want a practice
 * session to look for.
 *
 * No prototype screen exists for this; it is built in the goals screen's own
 * shape, because ADR-0021 put goals and personal requirements together in
 * progression and they are the same kind of thing to the candidate.
 *
 * A request is resolved by the server into observable criteria and comes
 * back as a draft, shown with those criteria before any session uses it. A
 * reframing stays on the requirement so the substitution can be read again,
 * and a refusal says why in the rule's own words while the request stays in
 * the field to be rewritten.
 */
export function RequirementsPanel() {
  const client = useQueryClient();
  const requirements = useQuery({
    queryKey: ["requirements"],
    queryFn: listRequirements,
  });
  // Progress is a separate read, so a failure there leaves every
  // requirement readable and changeable.
  const metrics = useQuery({
    queryKey: ["requirement-metrics"],
    queryFn: listRequirementMetrics,
  });
  const [intent, setIntent] = useState("");
  const [refusal, setRefusal] = useState<string | null>(null);

  const refresh = () =>
    client.invalidateQueries({ queryKey: ["requirements"] });
  const create = useMutation({
    mutationFn: (text: string) => createRequirement(text),
    onSuccess: () => {
      setIntent("");
      setRefusal(null);
      void refresh();
    },
    onError: (error: unknown) => {
      setRefusal(
        error instanceof ApiError && error.message
          ? error.message
          : "That could not be saved. Nothing you typed is lost; try again.",
      );
    },
  });
  const status = useMutation({
    mutationFn: ({
      id,
      next,
    }: {
      id: string;
      next: "active" | "paused" | "retired";
    }) => setRequirementStatus(id, next),
    onSuccess: () => void refresh(),
  });
  const erase = useMutation({
    mutationFn: (id: string) => eraseRequirement(id),
    // Erasing takes the results with it, so the progress is read again too.
    onSuccess: () => {
      void refresh();
      void client.invalidateQueries({ queryKey: ["requirement-metrics"] });
    },
  });

  return (
    <div className="space-y-4">
      <form
        className="space-y-2"
        onSubmit={(event) => {
          event.preventDefault();
          if (intent.trim() !== "") {
            create.mutate(intent.trim());
          }
        }}
      >
        <label className="block space-y-1">
          <span className="text-sm font-semibold">
            What should a session look for?
          </span>
          <textarea
            className="w-full rounded-md border border-border-strong bg-surface p-3 text-sm"
            rows={2}
            maxLength={500}
            value={intent}
            placeholder="For example: open with a proper greeting, or name the trade-offs behind a decision."
            onChange={(event) => setIntent(event.target.value)}
          />
        </label>
        {refusal ? (
          <p
            role="alert"
            className="rounded-md border border-border bg-surface-2 px-3 py-2 text-sm"
          >
            {refusal}
          </p>
        ) : null}
        <Button type="submit" variant="secondary" disabled={create.isPending}>
          See what this looks for
        </Button>
      </form>

      {requirements.isPending ? (
        <p className="text-sm text-fg-3">Loading your requirements…</p>
      ) : requirements.error ? (
        <p className="text-sm text-fg-3">
          Your requirements could not be loaded. They are stored and unchanged;
          only this view failed.
        </p>
      ) : (
        <ul className="space-y-3">
          {metrics.error ? (
            <li className="text-sm text-fg-3">
              Progress could not be loaded. Your results are stored and
              unchanged.
            </li>
          ) : null}
          {requirements.data.map((requirement) => (
            <li key={requirement.id}>
              <RequirementCard
                requirement={requirement}
                metrics={(metrics.data ?? []).filter(
                  (metric) => metric.requirement_id === requirement.id,
                )}
                onStatus={(next) => status.mutate({ id: requirement.id, next })}
                onErase={() => erase.mutate(requirement.id)}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function RequirementCard({
  requirement,
  metrics,
  onStatus,
  onErase,
}: {
  requirement: PersonalRequirement;
  metrics: RequirementMetric[];
  onStatus: (next: "active" | "paused" | "retired") => void;
  onErase: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  return (
    <div
      className="rounded-lg border border-border bg-surface p-4"
      data-testid={`requirement-${requirement.id}`}
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{requirement.intent}</span>
        <span className="rounded-full border border-border px-2 py-0.5 text-xs">
          {statusLabel(requirement.status)}
        </span>
        <span className="text-xs text-fg-3">version {requirement.version}</span>
      </div>

      <p className="mt-2 text-xs text-fg-3">A session will look for:</p>
      <ul className="mt-1 list-disc space-y-1 pl-5 text-sm">
        {requirement.criteria.map((criterion) => (
          <li key={criterion.id}>{criterion.statement}</li>
        ))}
      </ul>

      <RequirementProgress metrics={metrics} />

      {requirement.reframing ? (
        <p className="mt-2 text-sm text-fg-2">
          You asked about {requirement.prohibited ?? "something"} that is not
          assessed. {requirement.reframing}
        </p>
      ) : null}

      <div className="mt-3 flex flex-wrap gap-2">
        {requirement.status === "draft" && (
          <Button size="sm" onClick={() => onStatus("active")}>
            Use this
          </Button>
        )}
        {requirement.status === "active" && (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onStatus("paused")}
          >
            Pause
          </Button>
        )}
        {requirement.status === "paused" && (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onStatus("active")}
          >
            Use it again
          </Button>
        )}
        {requirement.status !== "retired" && requirement.status !== "draft" && (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onStatus("retired")}
          >
            Retire
          </Button>
        )}
        {!confirming && (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => setConfirming(true)}
          >
            Erase
          </Button>
        )}
      </div>

      {confirming ? (
        <div className="mt-3 space-y-2 rounded-md border border-border p-3">
          <p className="text-sm">
            Erasing removes this requirement, every version of it and every
            result recorded against it. Retiring keeps them.
          </p>
          <div className="flex gap-2">
            <Button size="sm" variant="secondary" onClick={onErase}>
              Erase it and its results
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => setConfirming(false)}
            >
              Keep it
            </Button>
          </div>
        </div>
      ) : null}
    </div>
  );
}

function statusLabel(status: PersonalRequirement["status"]): string {
  switch (status) {
    case "draft":
      return "not used yet";
    case "active":
      return "in use";
    case "paused":
      return "paused";
    default:
      return "retired";
  }
}
