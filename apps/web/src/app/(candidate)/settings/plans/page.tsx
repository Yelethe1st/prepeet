import { PlansScreen } from "@/features/plans/PlansScreen";
import { PageHeader } from "@/shared/components";

/**
 * The workspace's interview plans.
 *
 * A plan decides what a campaign's candidates are asked, which makes this the
 * most consequential configuration screen in the product and the one that
 * looks least like it. The editor exists to close that gap: it says what each
 * number does, and it shows what the plan would do to the people who sit it
 * before anybody saves.
 */
export default function PlansPage() {
  return (
    <>
      <PageHeader
        title="Interview plans"
        description="What a campaign&rsquo;s candidates are asked: which competencies get an opportunity, how long the interview runs, and what the interviewer says when the model does not answer. A published plan is never edited, so changing one writes a new version and the interviews already running keep the version they started on."
      />
      <section aria-label="Interview plans" className="mt-6">
        <PlansScreen />
      </section>
    </>
  );
}
