"use client";

import { TrendingUp } from "lucide-react";

import type {
  SkillEvidence,
  SkillHistory,
  SkillStanding,
} from "@/lib/api/skills";
import {
  Badge,
  Band,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
  SectionHead,
} from "@/shared/components";
import { EmptyState } from "@/shared/states";

/**
 * How many readings it takes before a direction is worth stating.
 *
 * Three, which is the prototype's own figure and its own reasoning: two points
 * make a straight line whatever the values are, so a direction drawn from two
 * of them says something that is not true.
 */
export const TREND_MINIMUM = 3;

/**
 * Progression: PRG-04's second screen, from candidate-progression.html.
 *
 * # What this screen is not allowed to draw
 *
 * The prototype's centrepiece is a line chart of readiness over time, with a
 * dashed target line at 80 and value labels on every point. It is not portable,
 * for the same two reasons the dashboard's dial is not. No endpoint returns a
 * readiness number: the progression endpoints answer bands with the standing of
 * the evidence behind them. And ADR-0015 forbids the figure directly, because a
 * number beside a person is read as a probability that hiring them succeeds,
 * and statistical-looking intervals are forbidden until QUA-03 calibrates them.
 *
 * So the change over time is the readings themselves, in the order they were
 * taken, with the direction stated in words. "Moved up" is a claim the bands
 * support. "Up eleven points" is the claim they do not, and the one this screen
 * exists to avoid making.
 *
 * # The refusal is the feature
 *
 * The prototype gives this screen three states rather than two, and the third
 * is the reason it is worth building carefully. A candidate with two readings
 * is told, in the prototype's own words, that two points make a straight line
 * whatever the numbers are. The readings are still shown; what is withheld is
 * the direction, which is the part that would be invented.
 *
 * A competency nobody has been asked about has no readings, so it has no
 * direction and no line. Plotting it flat at the bottom would draw a trend it
 * never had, which is the same mistake as scoring it zero.
 */
export function ProgressionScreen({ history }: { history: SkillHistory }) {
  const measured = history.competencies.filter(
    (competency) => competency.evidence.length > 0,
  );
  const unmeasured = history.competencies.filter(
    (competency) => competency.evidence.length === 0,
  );

  if (measured.length === 0 && unmeasured.length === 0) {
    return <NothingYet />;
  }

  return (
    <div className="flex flex-col gap-6">
      {measured.length === 0 ? <NothingYet /> : null}

      {measured.map((competency) => (
        <CompetencyHistory
          key={competency.competency_id}
          competency={competency}
        />
      ))}

      {unmeasured.length > 0 && (
        <section aria-labelledby="unmeasured-heading">
          <SectionHead
            id="unmeasured-heading"
            title="Nothing to plot for these yet"
          />
          <Card tone="subtle">
            <CardBody>
              <p className="text-sm leading-[1.55] text-fg-2">
                No session has been asked about{" "}
                {unmeasured.map((competency) => competency.name).join(", ")}, so
                there is no history to show. A competency you have not been
                asked about is not one you answered badly, and it is left out
                rather than drawn flat.
              </p>
            </CardBody>
          </Card>
        </section>
      )}
    </div>
  );
}

function NothingYet() {
  return (
    <EmptyState
      title="Nothing to plot yet"
      icon={TrendingUp}
      action={
        <ButtonLink href="/practice/new">Start your first interview</ButtonLink>
      }
    >
      <p>
        Progression is a picture of change over time, so it needs at least one
        finished session before it can show you anything. Your first session
        sets the baseline everything else is measured against.
      </p>
    </EmptyState>
  );
}

/** One competency's readings, oldest first, and what they do or do not say. */
function CompetencyHistory({ competency }: { competency: SkillStanding }) {
  // Oldest first: a history read left to right is a history read in the order
  // it happened, and the endpoint serves newest first.
  const readings = [...competency.evidence].sort(
    (left, right) =>
      Date.parse(left.observed_at) - Date.parse(right.observed_at),
  );

  const enough = readings.length >= TREND_MINIMUM;
  const direction = enough ? directionOf(readings) : null;

  return (
    <Card>
      <CardHeader>
        <div className="min-w-0">
          <h2>{competency.name}</h2>
          <p className="mt-0.5 text-xs text-fg-3">
            {readings.length} {readings.length === 1 ? "reading" : "readings"}
          </p>
        </div>
        {enough ? null : (
          <Badge tone="warning">
            {readings.length} of {TREND_MINIMUM}
          </Badge>
        )}
      </CardHeader>

      <CardBody>
        {enough ? (
          <p
            className="mb-4 text-sm leading-[1.6] text-fg-2"
            data-testid={`direction-${competency.competency_id}`}
          >
            {direction}
          </p>
        ) : (
          <div className="mb-4">
            <h3 className="text-sm font-semibold">
              Not enough readings to show a trend
            </h3>
            <p className="mt-1 text-sm leading-[1.6] text-fg-2">
              Two points make a straight line whatever the numbers are, so
              drawing a direction now would tell you something that is not true.
              With {TREND_MINIMUM} we can show direction; with six the direction
              is usually reliable.
            </p>
          </div>
        )}

        {/*
          The readings themselves, which are shown in every state. Withholding
          the direction is not the same as withholding the evidence, and a
          screen that shows nothing until it can draw a trend is a screen that
          is blank for everybody's first month.
        */}
        <ol
          className="flex flex-wrap gap-2"
          data-testid={`history-${competency.competency_id}`}
        >
          {readings.map((reading) => (
            <li
              key={`${reading.observed_at}-${reading.rubric_version}`}
              className="flex flex-col gap-1 rounded-md bg-surface-2 px-3 py-2"
            >
              <Band band={reading.band ?? "not assessed"} />
              <span className="font-mono text-2xs text-fg-3">
                {shortDate(reading.observed_at)}
              </span>
            </li>
          ))}
        </ol>
      </CardBody>
    </Card>
  );
}

/**
 * Which way the readings have gone, in words.
 *
 * Position on the scale the rubric itself pinned, not a distance: the bands are
 * ordered, so "later band is further along than the first" is a claim they
 * support, and "up eleven points" is one they do not. A band this build does
 * not recognise leaves the comparison unmade rather than guessing where it sits.
 */
const SCALE = ["insufficient", "concern", "developing", "solid", "strong"];

function directionOf(readings: SkillEvidence[]): string {
  const first = positionOf(readings[0]?.band);
  const last = positionOf(readings.at(-1)?.band);

  if (first === null || last === null) {
    return "These readings are on scales that cannot be compared, so no direction is claimed from them.";
  }
  if (last > first) {
    return "This has moved up the scale since the first reading. The readings below are in the order they were taken.";
  }
  if (last < first) {
    return "This has moved down the scale since the first reading. A later reading is a different session rather than a verdict on the earlier one, and the earlier evidence still stands.";
  }
  return "This has stayed at the same band since the first reading. The readings below are in the order they were taken.";
}

function positionOf(band: string | undefined): number | null {
  if (band === undefined) return null;
  const index = SCALE.indexOf(band.trim().toLowerCase());
  return index === -1 ? null : index;
}

function shortDate(iso: string): string {
  return new Date(iso).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}
