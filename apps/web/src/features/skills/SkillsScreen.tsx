"use client";

import { useState } from "react";

import { ChevronDown, ChevronUp, Target } from "lucide-react";

import {
  Band,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
  Icon,
  SectionHead,
} from "@/shared/components";
import { EmptyState } from "@/shared/states";

import type {
  SkillEvidence,
  SkillHistory,
  SkillStanding,
} from "@/lib/api/skills";

/**
 * The candidate's competencies, and the evidence behind each one.
 *
 * PRG-04 asks for three things, and each is a rule rather than a decoration.
 * A competency expands to the readings behind it with their dates, so a
 * standing can be argued with. Stale evidence says it is stale, because a
 * reading from six months ago and one from last week are different claims and
 * a screen that renders both as "solid" has quietly promoted a memory to a
 * measurement. And the chart carries a summary and a table, because a picture
 * is not a reading for everyone.
 *
 * The rule the whole progression context turns on applies hardest here: a
 * competency nobody has been asked about is not one somebody answered badly.
 * The screen is where that difference is most easily lost, so an unassessed
 * competency has no band, no bar and no position in any ordering that implies
 * one.
 */

/** How each standing is described, in words rather than by colour alone. */
const standingLabel: Record<string, string> = {
  fresh: "Fresh",
  aging: "Ageing",
  stale: "Stale",
  none: "Not yet assessed",
};

/**
 * Why a standing matters, said once so every row does not repeat it.
 *
 * Written as what it means for the candidate rather than as what the system
 * did: "worth revisiting" is actionable, "older than 90 days" is trivia.
 */
const standingMeaning: Record<string, string> = {
  fresh: "Measured recently.",
  aging: "Still current, and worth refreshing soon.",
  stale: "Old enough that it may no longer describe how you answer now.",
  none: "No session has covered this yet.",
};

export function SkillsScreen({ history }: { history: SkillHistory }) {
  const [open, setOpen] = useState<string | null>(null);

  if (history.competencies.length === 0) {
    return (
      // No heading of its own. This sits under the page's own `<h1>Skills</h1>`
      // and used to repeat it word for word, which is an outline claiming the
      // page is two pages and, on screen, a title rendered twice.
      <EmptyState
        title="Nothing measured yet"
        icon={Target}
        action={
          <ButtonLink variant="primary" href="/practice/new">
            Start a practice interview
          </ButtonLink>
        }
      >
        <p>
          Once you have practised, your competencies appear here with the
          evidence behind each one.
        </p>
      </EmptyState>
    );
  }

  return (
    // No heading of its own. The page's PageHeader owns the `h1`, and this
    // used to emit a second one with the same word directly beneath it.
    <div className="flex flex-col gap-6">
      <Card>
        <CardHeader>
          <h2>At a glance</h2>
        </CardHeader>
        <CardBody>
          <ChartSummary competencies={history.competencies} />
          <StandingsTable competencies={history.competencies} />
        </CardBody>
      </Card>

      <section aria-labelledby="competencies-heading">
        <SectionHead
          id="competencies-heading"
          title="Competencies"
          count={`${history.competencies.length}`}
        />
        <p className="mb-3 text-sm text-fg-2">
          Open a row to read the evidence behind its standing.
        </p>

        {/* `.accordion`: one surface, the rows divided rather than separated. */}
        <ul className="overflow-hidden rounded-lg border border-border bg-surface">
          {history.competencies.map((competency, index) => (
            <CompetencyRow
              key={competency.competency_id}
              competency={competency}
              first={index === 0}
              expanded={open === competency.competency_id}
              onToggle={() =>
                setOpen(
                  open === competency.competency_id
                    ? null
                    : competency.competency_id,
                )
              }
            />
          ))}
        </ul>
      </section>
    </div>
  );
}

/**
 * The chart's text alternative.
 *
 * Rendered whether or not a chart is, and not hidden from anyone. A summary
 * only screen readers receive is one nobody proofreads, and it is the sighted
 * reader in a hurry who most often wants the count rather than the shape.
 */
function ChartSummary({ competencies }: { competencies: SkillStanding[] }) {
  const counts = countByStanding(competencies);
  const described = (["fresh", "aging", "stale", "none"] as const)
    .filter((standing) => counts[standing] > 0)
    .map(
      (standing) =>
        `${counts[standing]} ${(standingLabel[standing] ?? standing).toLowerCase()}`,
    )
    .join(", ");

  return <p className="text-sm leading-[1.55] text-fg-2">{described}.</p>;
}

/** The same reading as a table, for anyone the chart does not serve. */
function StandingsTable({ competencies }: { competencies: SkillStanding[] }) {
  return (
    // `.table-wrap`: the table scrolls inside its own box rather than making
    // the page scroll sideways, which is what a narrow screen would otherwise
    // do to a three-column table.
    <div className="mt-4 overflow-x-auto rounded-md border border-border">
      <table className="w-full text-sm" aria-label="Competency standings">
        <thead>
          <tr>
            {["Competency", "Standing", "Readings"].map((heading) => (
              <th
                key={heading}
                scope="col"
                className={
                  "border-b border-border bg-surface-2 px-3.5 py-2.5 text-2xs " +
                  "font-bold tracking-[0.06em] whitespace-nowrap text-fg-3 uppercase " +
                  (heading === "Readings" ? "text-right" : "text-left")
                }
              >
                {heading}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {competencies.map((competency, index) => (
            <tr key={competency.competency_id}>
              <th
                scope="row"
                className={
                  "px-3.5 py-3 text-left font-medium text-fg " +
                  (index === 0 ? "" : "border-t border-border-subtle")
                }
              >
                {competency.name}
              </th>
              <td
                className={
                  "px-3.5 py-3 text-fg-2 " +
                  (index === 0 ? "" : "border-t border-border-subtle")
                }
              >
                {standingLabel[competency.standing]}
              </td>
              {/* An em dash would be the wrong character and a zero would be the
                  wrong claim, so the count of readings is given as a count. */}
              <td
                className={
                  "px-3.5 py-3 text-right tabular-nums text-fg-2 " +
                  (index === 0 ? "" : "border-t border-border-subtle")
                }
              >
                {competency.evidence.length}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function CompetencyRow({
  competency,
  first,
  expanded,
  onToggle,
}: {
  competency: SkillStanding;
  /** The first row carries no divider above it. */
  first: boolean;
  expanded: boolean;
  onToggle: () => void;
}) {
  const regionId = `evidence-${competency.competency_id}`;

  return (
    <li className={first ? "" : "border-t border-border"}>
      {/* `.accordion-trigger`: the whole row is the target, not the word. */}
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={expanded}
        aria-controls={regionId}
        className="flex w-full flex-wrap items-center justify-between gap-3 px-5 py-4 text-left text-sm font-semibold hover:bg-surface-2"
      >
        <span className="min-w-0">{competency.name}</span>
        <span className="flex items-center gap-3">
          {/* The band, but only where there is one. An unassessed competency
              shows its standing instead, which says no session has covered it
              rather than implying a low answer. */}
          {competency.band !== undefined && <Band band={competency.band} />}
          <span className="text-xs font-medium text-fg-3">
            {standingLabel[competency.standing]}
          </span>
          <Icon
            glyph={expanded ? ChevronUp : ChevronDown}
            size="sm"
            tone="text-fg-3"
          />
        </span>
      </button>
      {expanded && (
        <div
          id={regionId}
          role="region"
          aria-label={`${competency.name} evidence`}
          className="px-5 pb-[18px] text-sm leading-[1.6] text-fg-2"
        >
          <p>{standingMeaning[competency.standing]}</p>
          {competency.evidence.length === 0 ? (
            <p className="mt-2">No sessions have covered this yet.</p>
          ) : (
            <ol className="mt-3 flex flex-col gap-2">
              {competency.evidence.map((reading) => (
                <EvidenceItem
                  key={`${reading.observed_at}-${reading.rubric_version}`}
                  reading={reading}
                />
              ))}
            </ol>
          )}
        </div>
      )}
    </li>
  );
}

/**
 * One reading, with what judged it and when.
 *
 * The rubric version is shown rather than hidden as an implementation detail:
 * two readings under different rubrics are not the same measurement, and a
 * candidate comparing them deserves to know which is which.
 */
function EvidenceItem({ reading }: { reading: SkillEvidence }) {
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md bg-surface-2 px-3 py-2">
      <span className="text-xs font-medium text-fg">
        {formatObserved(reading.observed_at)}
      </span>
      <Band band={reading.band} />
      <span className="text-xs text-fg-3">
        {standingLabel[reading.standing]}
      </span>
      <span className="ml-auto font-mono text-2xs text-fg-3">
        Rubric {reading.rubric_version}
      </span>
    </li>
  );
}

/** Counts per standing, including the ones at zero so the shape is stable. */
function countByStanding(competencies: SkillStanding[]) {
  const counts = { fresh: 0, aging: 0, stale: 0, none: 0 };
  for (const competency of competencies) {
    if (competency.standing in counts) {
      counts[competency.standing as keyof typeof counts] += 1;
    }
  }
  return counts;
}

/**
 * A date a person reads, in the candidate's own locale-independent form.
 *
 * Long month names rather than a numeric date, because 03/04 means two
 * different days depending on where the reader is and a competency history is
 * exactly where that ambiguity costs something.
 */
function formatObserved(observedAt: string): string {
  return new Date(observedAt).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
}
