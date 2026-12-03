import { CadenceCard } from "@/features/goals/CadenceCard";
import { GoalsScreen } from "@/features/goals/GoalsScreen";
import { PracticeHistoryPanel } from "@/features/requirements/PracticeHistoryPanel";
import { RequirementsPanel } from "@/features/requirements/RequirementsPanel";
import { ButtonLink, PageHeader } from "@/shared/components";

/**
 * The goals destination: information-architecture's /candidate/goals.
 *
 * Targets the candidate set for themselves, tracked from their own
 * sessions. Nothing here counts what they did not do.
 */
export default function GoalsPage() {
  return (
    <>
      <PageHeader
        eyebrow="Your practice"
        title="Your goals"
        description="What you decided to work on, and what your own sessions say about it. Each one tracks itself; none of them keeps score of the weeks you did not practise."
        actions={
          <ButtonLink href="/practice/new">Start an interview</ButtonLink>
        }
      />
      <section aria-label="Goals" className="mt-6 space-y-6">
        {/* The weekly cadence first, as the prototype's goal list has it. */}
        <CadenceCard />
        <GoalsScreen />
      </section>
      {/*
        Personal requirements beside goals, as ADR-0021 keeps them together:
        a goal tracks a competency over sessions, and a requirement is what
        the candidate asks one session to look for.
      */}
      <section aria-labelledby="requirements-heading" className="mt-10">
        <h2 id="requirements-heading" className="text-base font-semibold">
          What your sessions look for
        </h2>
        <p className="mt-1 text-sm text-fg-2">
          Write something you want to practise, in your own words. You see what
          a session would look for before you use it, and you choose which
          sessions use it when you start one.
        </p>
        <div className="mt-4">
          <RequirementsPanel />
        </div>
      </section>
      {/*
        The history those requirements and sessions build up, and the
        candidate's control over it. The dashboard's "Change this" links here.
      */}
      <section
        id="practice-history"
        aria-labelledby="practice-history-heading"
        className="mt-10"
      >
        <h2 id="practice-history-heading" className="text-base font-semibold">
          Your practice history
        </h2>
        <div className="mt-4">
          <PracticeHistoryPanel />
        </div>
      </section>
    </>
  );
}
