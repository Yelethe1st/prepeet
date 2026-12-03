import type { RequirementMetric } from "@/lib/api/requirements";

/**
 * One personal requirement's progress (PRG-06), shown on its card.
 *
 * No prototype screen draws this. The "sessions towards a trend" bar is
 * the prototype progression screen's pattern (candidate-progression.html),
 * reused so the product has one way of saying "not enough yet".
 *
 * Results are counted in sessions rather than shown as the rate. The rate
 * is served with its definition, and a percentage on a card is the number
 * people read without the definition; "achieved in 3 of 4 sessions" says
 * the same thing and cannot be mistaken for a grade.
 *
 * Sessions that gave no fair chance are counted on their own line and
 * never inside the results, and each series compares one role, one shape
 * and one criteria version, so nothing here averages incomparable sessions.
 */
export function RequirementProgress({
  metrics,
}: {
  metrics: RequirementMetric[];
}) {
  if (metrics.length === 0) {
    return null;
  }
  return (
    <section aria-label="Progress" className="mt-3 space-y-3">
      <p className="text-xs text-fg-3">Progress so far:</p>
      {metrics.length > 1 && (
        <p className="text-xs text-fg-3">
          Sessions for a different role, interview shape or criteria version are
          kept apart, never averaged.
        </p>
      )}
      <ul className="space-y-3">
        {metrics.map((metric) => (
          <li
            key={`${metric.criterion_version}-${metric.role_id}-${metric.shape_id}`}
            className="rounded-md border border-border p-3"
            data-testid="metric-series"
          >
            <Series metric={metric} />
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The number of sessions a trend needs, as the server defines it. */
const trendSessions = 3;

function Series({ metric }: { metric: RequirementMetric }) {
  const towards = Math.min(metric.assessed, trendSessions);
  return (
    <>
      <div className="flex flex-wrap items-baseline gap-x-2">
        <span className="text-sm font-semibold">
          {metric.role_title}, {metric.shape_title}
        </span>
        <span className="text-xs text-fg-3">
          criteria version {metric.criterion_version}
        </span>
      </div>

      <p className="mt-1 text-sm" data-testid="metric-result">
        {result(metric)}
      </p>
      {metric.not_assessable > 0 && (
        <p className="mt-1 text-xs text-fg-2" data-testid="metric-unassessable">
          {unassessable(metric.not_assessable)}
        </p>
      )}

      {metric.sufficiency === "sufficient" ? (
        <p className="mt-2 text-xs text-fg-2">
          Enough sessions to read a trend.
        </p>
      ) : (
        <div className="mt-2">
          <div
            role="img"
            aria-label={`${towards} of ${trendSessions} sessions towards a trend`}
            className="h-1.5 overflow-hidden rounded-full bg-surface-3"
          >
            <span
              className="block h-full bg-warning"
              style={{ width: `${(towards / trendSessions) * 100}%` }}
            />
          </div>
          <p aria-hidden="true" className="mt-1 text-xs text-fg-3">
            {towards} of {trendSessions} sessions towards a trend
          </p>
        </div>
      )}

      {metric.last_observed_at && (
        <p className="mt-2 text-xs text-fg-3" data-testid="metric-evidence">
          {evidence(metric)}
        </p>
      )}

      <details className="mt-2 text-xs text-fg-2">
        <summary className="cursor-pointer text-fg-3">
          How this is measured
        </summary>
        <p className="mt-1">{metric.definition}</p>
        <p className="mt-1">Compared across: {metric.comparison_basis}</p>
      </details>
    </>
  );
}

/** The results, in sessions. Only the outcomes that happened are named. */
function result(metric: RequirementMetric): string {
  if (metric.assessed === 0) {
    return "No session has measured this yet.";
  }
  const parts = [
    `Achieved in ${metric.achieved} of ${metric.assessed} ${sessions(metric.assessed)}`,
  ];
  if (metric.partially_achieved > 0) {
    parts.push(`partly in ${metric.partially_achieved}`);
  }
  if (metric.not_demonstrated > 0) {
    parts.push(`not shown in ${metric.not_demonstrated}`);
  }
  return `${parts.join(", ")}.`;
}

function unassessable(count: number): string {
  return count === 1
    ? "1 session gave no fair chance to show it, so it is not counted."
    : `${count} sessions gave no fair chance to show it, so they are not counted.`;
}

function sessions(count: number): string {
  return count === 1 ? "session" : "sessions";
}

/** When it was last measured, and a word of caution once that has aged. */
function evidence(metric: RequirementMetric): string {
  const when = new Date(metric.last_observed_at as string).toLocaleDateString(
    "en-GB",
    { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" },
  );
  if (metric.evidence_standing === "stale") {
    return `Last measured ${when}, long enough ago that it may not reflect you now.`;
  }
  return `Last measured ${when}.`;
}
