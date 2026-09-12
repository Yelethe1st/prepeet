import { ResultsScreen } from "@/features/results/ResultsScreen";
import { PageHeader } from "@/shared/components";

/**
 * The outcome destination: information-architecture's
 * /candidate/session/[id]/results. The page hands the session id to the
 * screen; every judgment shown is the server's.
 */
export default async function ResultsPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <PageHeader
        title="Outcome and evidence"
        description="The record of this session: each competency's result, the exact sentences behind it, and the transcript. This page is read-only and never changes."
      />
      <section aria-label="Outcome and evidence" className="mt-6">
        <ResultsScreen sessionId={id} />
      </section>
    </>
  );
}
