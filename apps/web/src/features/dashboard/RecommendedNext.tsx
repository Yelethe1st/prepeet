"use client";

import { useQuery } from "@tanstack/react-query";

import {
  getPracticeSuggestions,
  type CompetencyTarget,
  type PracticeSuggestions,
  type RequirementSuggestion,
} from "@/lib/api/practice";
import {
  Badge,
  type BadgeTone,
  ButtonLink,
  Card,
  CardBody,
  SectionHead,
  TextLink,
} from "@/shared/components";

/**
 * "Recommended next", from candidate-dashboard.html (PRG-05, PRG-06).
 *
 * The prototype's two cards are invented sessions: a persona, a duration
 * and a shape the server never chose. What the server does choose is which
 * competencies the next session should reach first and which of the
 * candidate's own requirements are worth choosing again, each with the
 * sentence that explains it, so that is what the cards hold. The gap is
 * recorded under WEB-06.
 *
 * Every sentence is the server's. A screen that wrote its own explanation
 * of a recommendation would be a second explanation, and the one that
 * drifted would be the one the candidate read.
 */
export function RecommendedNext() {
  const suggestions = useQuery({
    queryKey: ["practice-suggestions"],
    queryFn: getPracticeSuggestions,
  });

  if (suggestions.isPending) {
    return null;
  }
  if (suggestions.isError) {
    return (
      <section aria-labelledby="next-heading" className="mt-8">
        <SectionHead id="next-heading" title="Recommended next" />
        <Card tone="subtle">
          <CardBody>
            <p className="text-sm text-fg-2" role="status">
              Suggestions could not be loaded. Your history is unchanged; only
              this view failed.
            </p>
          </CardBody>
        </Card>
      </section>
    );
  }
  return <Suggestions suggestions={suggestions.data} />;
}

function Suggestions({ suggestions }: { suggestions: PracticeSuggestions }) {
  if (!suggestions.personalisation_enabled) {
    return (
      <section aria-labelledby="next-heading" className="mt-8">
        <SectionHead id="next-heading" title="Recommended next" />
        <Card tone="subtle">
          <CardBody>
            <p className="text-sm text-fg-2">
              You have turned off using your practice history, so nothing here
              is suggested from it and each session follows its plan&apos;s own
              order. Nothing was deleted.{" "}
              <TextLink href="/goals#practice-history">Change this</TextLink>
            </p>
          </CardBody>
        </Card>
      </section>
    );
  }

  const competencies = suggestions.competencies;
  if (competencies === undefined && suggestions.requirements.length === 0) {
    return null;
  }

  return (
    <section aria-labelledby="next-heading" className="mt-8">
      <SectionHead
        id="next-heading"
        title="Recommended next"
        action={<TextLink href="/practice/new">Configure your own</TextLink>}
      />
      <div className="grid gap-4 md:grid-cols-2">
        {competencies !== undefined && (
          <Card>
            <CardBody>
              <div data-testid="competency-suggestion">
                <h3 className="text-base font-semibold">
                  For {competencies.role_title}
                </h3>
                {competencies.cautious && competencies.caution ? (
                  <p className="mt-1 text-sm text-fg-2">
                    {competencies.caution}
                  </p>
                ) : null}
                <ul className="mt-3 flex flex-col gap-3">
                  {competencies.targeted.map((target) => (
                    <TargetRow key={target.competency_id} target={target} />
                  ))}
                </ul>
                <BreadthNote
                  covers={competencies.covers}
                  targeted={competencies.targeted}
                />
                <div className="mt-4">
                  <ButtonLink size="sm" href="/practice/new">
                    Start an interview
                  </ButtonLink>
                </div>
              </div>
            </CardBody>
          </Card>
        )}
        {suggestions.requirements.map((suggestion) => (
          <RequirementCard
            key={suggestion.requirement_id}
            suggestion={suggestion}
          />
        ))}
      </div>
    </section>
  );
}

/** One targeted competency: why, in the server's sentence. */
function TargetRow({ target }: { target: CompetencyTarget }) {
  const label = targetLabels[target.reason];
  return (
    <li className="text-sm" data-testid={`target-${target.competency_id}`}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{readable(target.competency_id)}</span>
        <Badge tone={label.tone}>{label.text}</Badge>
      </div>
      <p className="mt-1 text-fg-2">{target.because}</p>
    </li>
  );
}

/**
 * What the next session covers beyond the targets. Shown because PRG-05's
 * whole rule is that targeting never becomes the session, and a card that
 * listed only the targets would say the opposite.
 */
function BreadthNote({
  covers,
  targeted,
}: {
  covers: string[];
  targeted: CompetencyTarget[];
}) {
  const chosen = new Set(targeted.map((target) => target.competency_id));
  const rest = covers.filter((competency) => !chosen.has(competency));
  if (rest.length === 0) {
    return null;
  }
  return (
    <p className="mt-3 text-sm text-fg-2">
      The session also covers {rest.map(readable).join(", ")}, so it is never
      only about what is listed here.
    </p>
  );
}

/** One requirement worth choosing again, with what to try. */
function RequirementCard({
  suggestion,
}: {
  suggestion: RequirementSuggestion;
}) {
  const label = requirementLabels[suggestion.reason];
  return (
    <Card>
      <CardBody>
        <div
          data-testid={`requirement-suggestion-${suggestion.requirement_id}`}
        >
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={label.tone}>{label.text}</Badge>
            <span className="text-xs text-fg-3">Something you asked for</span>
          </div>
          <h3 className="mt-2 text-base font-semibold">{suggestion.intent}</h3>
          <p className="mt-1 text-sm text-fg-2">{suggestion.because}</p>
          {suggestion.drills.length > 0 && (
            <>
              <p className="mt-3 text-xs font-semibold text-fg-3">Try this</p>
              <ul className="mt-1 list-disc space-y-1 pl-5 text-sm">
                {suggestion.drills.map((drill) => (
                  <li key={drill}>{drill}</li>
                ))}
              </ul>
            </>
          )}
          <p className="mt-3 text-sm">
            Choose it when you start your next interview.
            {suggestion.last_session_id ? (
              <>
                {" "}
                <TextLink
                  href={`/session/${suggestion.last_session_id}/results`}
                >
                  See the session it is based on
                </TextLink>
              </>
            ) : null}
          </p>
        </div>
      </CardBody>
    </Card>
  );
}

const targetLabels: Record<
  CompetencyTarget["reason"],
  { text: string; tone: BadgeTone }
> = {
  never_observed: { text: "Not asked yet", tone: "neutral" },
  below_band: { text: "Below the top band", tone: "warning" },
  stale_evidence: { text: "Worth checking again", tone: "info" },
};

/*
  An unmeasured requirement is neutral, never a warning: the session made no
  room, which is a fact about the session.
*/
const requirementLabels: Record<
  RequirementSuggestion["reason"],
  { text: string; tone: BadgeTone }
> = {
  untried: { text: "Not chosen yet", tone: "neutral" },
  unmeasured: { text: "Not measured yet", tone: "neutral" },
  not_shown: { text: "Not shown last time", tone: "warning" },
  partly_shown: { text: "Partly shown", tone: "info" },
};

/** A competency identifier as words: "systems-design" as "Systems design". */
function readable(id: string): string {
  const words = id.replace(/-/g, " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}
