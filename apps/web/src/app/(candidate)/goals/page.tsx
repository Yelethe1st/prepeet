import { GoalsScreen } from "@/features/goals/GoalsScreen";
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
      <section aria-label="Goals" className="mt-6">
        <GoalsScreen />
      </section>
    </>
  );
}
