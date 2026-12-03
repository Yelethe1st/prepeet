"use client";

import { History } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState, type ReactNode } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ApiError } from "@/lib/api/client";
import {
  EmptyState,
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
} from "@/shared/states";

import {
  deleteSession,
  listSessions,
  type InterviewSession,
} from "@/lib/api/sessions";
import { STATE_ROWS, type FilterGroup, type MachineState } from "./states";
import { Banner, Button, ButtonLink } from "@/shared/components";

/**
 * The session history - SES-07, from the prototype's candidate-sessions
 * screen with the recorded gap fixed: every state the machine can reach
 * has a row vocabulary (states.ts) and the completeness test walks the
 * machine's own list, so "abandoned"-style invented states and hidden
 * expired rows are both structurally impossible.
 *
 * The filter is the URL's: read from the query string, written back on
 * change, so a refresh or a shared link keeps it.
 */

const FILTERS: { key: FilterGroup | "all"; label: string }[] = [
  { key: "all", label: "All" },
  { key: "active", label: "In motion" },
  { key: "finished", label: "Finished" },
  { key: "attention", label: "Needs attention" },
];

/**
 * What the screen hands a step-up prompt. Declared here rather than imported
 * from the step-up feature, because a feature never imports another: the
 * route supplies the prompt (WEB architecture rule).
 */
export interface StepUpSlot {
  onConfirmed: () => void;
  onCancel: () => void;
}

export function SessionsScreen({
  renderStepUp,
}: {
  /** Renders the prompt that proves who the person is again. Without it, a
   * refusal for an old sign-in says to sign in again. */
  renderStepUp?: (slot: StepUpSlot) => ReactNode;
} = {}) {
  // No silent retries: a history read that fails is told at once, with a
  // retry the person chooses, exactly as the other session screens do.
  const sessions = useQuery({
    queryKey: ["sessions"],
    queryFn: listSessions,
    retry: false,
  });
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const raw = params.get("filter");
  // Said once the list has refreshed without the session, so the person is
  // told what happened to the row that just disappeared.
  const [deleted, setDeleted] = useState(false);
  const filter: FilterGroup | "all" =
    raw === "active" || raw === "finished" || raw === "attention" ? raw : "all";

  if (sessions.isPending) {
    return (
      <LoadingSurface label="Loading your sessions">
        <SkeletonBlock className="h-[80px]" />
        <SkeletonText />
        <SkeletonBlock className="h-[80px]" />
      </LoadingSurface>
    );
  }
  if (sessions.error) {
    const failure =
      sessions.error instanceof ApiError ? sessions.error : undefined;
    return (
      <ErrorState
        what="Your session history could not be loaded"
        safe="The sessions themselves are unaffected."
        action={
          <Button variant="secondary" onClick={() => void sessions.refetch()}>
            Try again
          </Button>
        }
        reference={failure?.requestId ?? "no request id"}
      />
    );
  }

  if (sessions.data.length === 0) {
    return (
      <>
        {deleted ? (
          <Banner tone="success">
            Session deleted. Your progress has been recalculated from your other
            sessions.
          </Banner>
        ) : null}
        <EmptyState
          title="No practice sessions yet"
          icon={History}
          action={
            <ButtonLink variant="primary" href="/practice/new">
              Start a practice interview
            </ButtonLink>
          }
        >
          <p>
            Your history lives here: every session, whatever became of it, with
            the way onward from each.
          </p>
        </EmptyState>
      </>
    );
  }

  const shown = sessions.data.filter(
    (session) => filter === "all" || rowFor(session.state).group === filter,
  );

  return (
    <div className="space-y-4">
      {deleted ? (
        <Banner tone="success">
          Session deleted. Your progress has been recalculated from your other
          sessions.
        </Banner>
      ) : null}
      <div role="tablist" aria-label="Filter sessions" className="flex gap-2">
        {FILTERS.map(({ key, label }) => (
          <button
            key={key}
            role="tab"
            aria-selected={filter === key}
            className={`rounded-full border border-border px-3 py-1 text-sm ${
              filter === key ? "bg-accent-soft font-semibold" : ""
            }`}
            onClick={() =>
              router.replace(
                key === "all" ? pathname : `${pathname}?filter=${key}`,
                { scroll: false },
              )
            }
          >
            {label}
          </button>
        ))}
      </div>

      {shown.length === 0 ? (
        <p className="text-sm text-fg-2" role="status">
          Nothing under this filter. Every session still exists under All.
        </p>
      ) : (
        <ul className="space-y-3">
          {shown.map((session) => (
            <SessionRow
              key={session.id}
              session={session}
              onDeleted={() => setDeleted(true)}
              renderStepUp={renderStepUp}
            />
          ))}
        </ul>
      )}
    </div>
  );
}

/**
 * States something is still working on: running, or being composed,
 * sealed or evaluated. The server refuses to delete these, and the row does
 * not offer to, so the button is never one that fails.
 */
const BUSY = new Set([
  "composing",
  "connecting",
  "in_progress",
  "reconnecting",
  "finalizing",
  "evaluating",
]);

/** One session: when, what, where it stands, and the action that applies. */
function SessionRow({
  session,
  onDeleted,
  renderStepUp,
}: {
  session: InterviewSession;
  onDeleted: () => void;
  renderStepUp?: (slot: StepUpSlot) => ReactNode;
}) {
  const row = rowFor(session.state);
  const [confirming, setConfirming] = useState(false);
  return (
    <li
      data-testid={`session-${session.state}`}
      data-session-id={session.id}
      className="rounded-lg border border-border bg-surface px-4 py-3"
    >
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0 flex-1">
          <p className="text-sm font-semibold">
            {new Date(session.created_at).toLocaleDateString()} ·{" "}
            {session.config.minutes} minutes
          </p>
          <p className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-fg-2">
            <span>{row.label}</span>
            {session.failure_code && (
              <span className="font-mono">{session.failure_code}</span>
            )}
          </p>
        </div>
        <ButtonLink variant="secondary" size="sm" href={row.href(session.id)}>
          {row.action}
        </ButtonLink>
        {BUSY.has(session.state) || confirming ? null : (
          <Button
            variant="ghost"
            size="sm"
            aria-label="Delete this session"
            onClick={() => setConfirming(true)}
          >
            Delete
          </Button>
        )}
      </div>
      {confirming ? (
        <ConfirmDelete
          sessionId={session.id}
          onCancel={() => setConfirming(false)}
          onDeleted={onDeleted}
          renderStepUp={renderStepUp}
        />
      ) : null}
    </li>
  );
}

/**
 * The confirmation, in words: what goes, what stays, and that it cannot be
 * undone, with the way to keep a copy first. Deleting is the person's
 * second, deliberate act, never the first click.
 */
function ConfirmDelete({
  sessionId,
  onCancel,
  onDeleted,
  renderStepUp,
}: {
  sessionId: string;
  onCancel: () => void;
  onDeleted: () => void;
  renderStepUp?: (slot: StepUpSlot) => ReactNode;
}) {
  const client = useQueryClient();
  const remove = useMutation({
    mutationFn: () => deleteSession(sessionId),
    onSuccess: () => {
      onDeleted();
      // Every screen that reads progress is recalculated from what remains,
      // so every cached read is stale.
      void client.invalidateQueries();
    },
  });
  const stepUp =
    remove.error instanceof ApiError &&
    remove.error.code === "STEP_UP_REQUIRED";

  return (
    <div
      role="group"
      aria-label="Delete this session"
      className="mt-3 space-y-2 rounded-md bg-surface-2 px-3 py-3 text-sm"
    >
      <p className="font-semibold">Delete this session?</p>
      <p className="text-fg-2">
        Its transcript, recording and evaluation go, along with the progress
        readings it produced and any retakes made from it. Your goals stay, and
        your progress is recalculated from your other sessions. This cannot be
        undone.
      </p>
      <p>
        <Link className="text-primary underline" href="/privacy/requests">
          Download your data first
        </Link>
      </p>
      {stepUp && renderStepUp ? (
        renderStepUp({
          onConfirmed: () => {
            // Proved; the deletion the person asked for goes ahead.
            remove.reset();
            remove.mutate();
          },
          onCancel,
        })
      ) : stepUp ? (
        <p role="alert" className="font-semibold text-danger">
          For your protection, deleting needs a recent sign-in.{" "}
          <Link className="underline" href="/login">
            Sign in again
          </Link>
          , then delete it.
        </p>
      ) : remove.isError ? (
        <p role="alert" className="font-semibold text-danger">
          {remove.error instanceof ApiError
            ? remove.error.message
            : "The session could not be deleted. Nothing changed; try again."}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          variant="danger"
          size="sm"
          busy={remove.isPending}
          onClick={() => remove.mutate()}
        >
          Yes, delete it
        </Button>
        <Button variant="ghost" size="sm" onClick={onCancel}>
          Keep it
        </Button>
      </div>
    </div>
  );
}

/** The vocabulary row for a state; an unknown state reads as itself with
 * the safest action, rather than crashing history over a new word. */
function rowFor(state: string) {
  return (
    STATE_ROWS[state as MachineState] ?? {
      label: state,
      group: "attention" as const,
      action: "See status",
      href: (id: string) => `/session/${id}/complete`,
    }
  );
}
