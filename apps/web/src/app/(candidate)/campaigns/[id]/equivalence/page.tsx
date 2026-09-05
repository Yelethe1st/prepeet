import { EquivalenceScreen } from "@/features/campaigns/EquivalenceScreen";

/**
 * Whether this campaign offered its candidates the same interview.
 *
 * Criterion 17's destination. Opportunity, never outcome: the page says what
 * each candidate was offered and nothing about how any of them answered,
 * because the person reading it is the same person deciding whether to advance
 * somebody.
 *
 * Access is the campaign join, exactly as for the roster. A recruiter not on
 * this campaign gets the same absence a wrong identifier does, which matters
 * more here than elsewhere: a fairness report about another company's hiring
 * is among the last documents that should be reachable by guessing.
 */
export default async function EquivalencePage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <div className="page-header">
        <div>
          <h1>Equal opportunity</h1>
          <p className="page-desc">
            Whether every candidate in this campaign was offered the same
            required coverage, within the same limits on follow-up questions.
            This is about what the interview offered them, not how they
            answered.
          </p>
        </div>
      </div>
      <section aria-label="Campaign equivalence report" className="mt-6">
        <EquivalenceScreen campaignId={id} />
      </section>
    </>
  );
}
