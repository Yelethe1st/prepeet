"use client";

import { useQuery } from "@tanstack/react-query";
import { Check, Dot, Minus, Repeat } from "lucide-react";

import { getCadence, type PracticeCadence } from "@/lib/api/goals";
import { Badge, Button, Card, CardBody } from "@/shared/components";
import { ErrorState, LoadingSurface, SkeletonBlock } from "@/shared/states";

/**
 * The weekly practice cadence (PRG-03's second box), ported from the
 * cadence card on screens/candidate-goals.html.
 *
 * One deliberate departure from the prototype: it has no weekly target.
 * The prototype's card reads "Three practice sessions a week" with a 2/3
 * bar, and the domain refuses that shape, because a target is a number a
 * quiet week falls short of. What is left is everything the candidate did:
 * weeks in a row, the longest run, and the days they practised.
 *
 * Streaks encourage without shaming, so every sentence below describes
 * something done. A lapsed run reads as resting with the best run kept, a
 * first-run candidate is welcomed rather than told they are behind, and a
 * day with no session is drawn as nothing rather than as a miss.
 */
export function CadenceCard() {
  const cadence = useQuery({ queryKey: ["cadence"], queryFn: getCadence });

  if (cadence.isPending) {
    return (
      <LoadingSurface label="Loading your practice cadence">
        <SkeletonBlock className="h-[180px]" />
      </LoadingSurface>
    );
  }
  if (cadence.error) {
    return (
      <ErrorState
        what="Your practice cadence could not be loaded"
        safe="Your sessions are stored and unchanged; only this view failed."
        action={
          <Button variant="secondary" onClick={() => void cadence.refetch()}>
            Try again
          </Button>
        }
        reference="no request id"
      />
    );
  }

  const data = cadence.data;
  const days = lastSevenDays(data);
  return (
    <Card>
      <CardBody>
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone="primary">
            <Repeat aria-hidden="true" className="size-3.5" />
            Cadence
          </Badge>
          <Badge tone="outline">Weekly</Badge>
        </div>
        <h3 className="mt-2 text-base font-semibold">Your practice weeks</h3>
        <p className="mt-1 text-sm" data-testid="cadence-standing">
          {standing(data)}
        </p>

        {data.weeks_practised > 0 && (
          <dl className="mt-3 flex flex-wrap gap-x-6 gap-y-1 text-sm">
            <div className="flex gap-1.5">
              <dt className="text-fg-3">Longest run</dt>
              <dd data-testid="longest-run" className="font-semibold">
                {weeks(data.longest_run)}
              </dd>
            </div>
            <div className="flex gap-1.5">
              <dt className="text-fg-3">Weeks practised</dt>
              <dd data-testid="weeks-practised" className="font-semibold">
                {data.weeks_practised}
              </dd>
            </div>
          </dl>
        )}

        <h4 className="mt-4 mb-2 text-xs font-bold uppercase tracking-[.08em] text-fg-3">
          Last seven days
        </h4>
        <ul className="flex gap-1.5" data-testid="last-seven-days">
          {days.map((day) => (
            <li
              key={day.iso}
              className="min-w-0 flex-1 text-center"
              data-today={day.today ? "true" : undefined}
            >
              <span
                aria-hidden="true"
                className="mb-1 block text-2xs font-bold tracking-[.04em] text-fg-3"
              >
                {day.short}
              </span>
              <span aria-hidden="true" className={cellClass(day)}>
                {day.practised ? (
                  <Check className="size-3.5" />
                ) : day.today ? (
                  <Dot className="size-4" />
                ) : (
                  <Minus className="size-3.5" />
                )}
              </span>
              <span className="sr-only">{day.spoken}</span>
            </li>
          ))}
        </ul>
        <p className="mt-2 text-xs text-fg-3" data-testid="cadence-summary">
          {summary(days)}
        </p>
      </CardBody>
    </Card>
  );
}

/** One of the seven cells, with everything a reader needs to say it. */
interface Day {
  iso: string;
  short: string;
  long: string;
  spoken: string;
  practised: boolean;
  today: boolean;
}

/**
 * The seven days ending on the server's as_of, oldest first.
 *
 * Laid out from as_of rather than the browser's clock, and formatted in
 * UTC, because the server counted the week in UTC and a cell must mean the
 * day the server measured.
 */
function lastSevenDays(cadence: PracticeCadence): Day[] {
  const practised = new Set(cadence.last_seven_days);
  const end = Date.parse(`${cadence.as_of}T00:00:00Z`);
  const days: Day[] = [];
  for (let back = 6; back >= 0; back--) {
    const date = new Date(end - back * 86_400_000);
    const iso = date.toISOString().slice(0, 10);
    const today = back === 0;
    const long = format(date, {
      weekday: "long",
      day: "numeric",
      month: "long",
    });
    const did = practised.has(iso);
    const state = did ? "practised" : today ? "nothing yet" : "no session";
    days.push({
      iso,
      short: format(date, { weekday: "short" }),
      long,
      spoken: `${long}${today ? ", today" : ""}: ${state}`,
      practised: did,
      today,
    });
  }
  return days;
}

function format(date: Date, options: Intl.DateTimeFormatOptions): string {
  return date.toLocaleDateString("en-GB", { ...options, timeZone: "UTC" });
}

function cellClass(day: Day): string {
  const base = "grid h-9 place-items-center rounded-md border";
  if (day.practised) {
    return `${base} border-primary-border bg-primary-soft text-primary-soft-fg`;
  }
  if (day.today) {
    return `${base} border-dashed border-primary text-primary`;
  }
  return `${base} border-border bg-surface-3 text-fg-muted`;
}

/** The one sentence about the run, always about something done. */
function standing(cadence: PracticeCadence): string {
  if (cadence.weeks_practised === 0) {
    return "Your first session starts your weekly practice record.";
  }
  if (cadence.resting) {
    return `Resting. Your longest run was ${weeks(cadence.longest_run)}, and it stays yours.`;
  }
  if (cadence.active_this_week) {
    return `${weeks(cadence.run)} in a row, this one included.`;
  }
  return `${weeks(cadence.run)} in a row. A session any time this week carries it on.`;
}

function weeks(count: number): string {
  return `${count} ${count === 1 ? "week" : "weeks"}`;
}

/**
 * The prototype's chart summary: the cells in words, for anybody not
 * reading them. Months are named once when every day shares one.
 */
function summary(days: Day[]): string {
  const practised = days.filter((day) => day.practised);
  const first = practised[0];
  if (first === undefined) {
    return "Nothing recorded in the last 7 days.";
  }
  const sameMonth =
    new Set(practised.map((day) => day.iso.slice(0, 7))).size === 1;
  const names = practised.map((day) =>
    sameMonth
      ? format(new Date(`${day.iso}T00:00:00Z`), {
          weekday: "long",
          day: "numeric",
        })
      : day.long,
  );
  const last = names.pop();
  const listed = names.length === 0 ? last : `${names.join(", ")} and ${last}`;
  const month = sameMonth
    ? ` ${format(new Date(`${first.iso}T00:00:00Z`), { month: "long" })}`
    : "";
  return `Practised on ${practised.length} of the last 7 days: ${listed}${month}.`;
}
