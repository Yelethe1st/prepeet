import { CompleteScreen } from "@/features/complete/CompleteScreen";
import { ConfidenceCheck } from "@/features/confidence/ConfidenceCheck";
import { PageHeader } from "@/shared/components";

/**
 * The completion destination: information-architecture's
 * /candidate/session/[id]/complete. Durable by construction: everything
 * shown is the server's session read, so returning later answers the same.
 */
export default async function CompletePage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <PageHeader
        title="Session finished"
        description="What happens now, and where the results appear when they are ready."
      />
      <section aria-label="Completion status" className="mt-6">
        <CompleteScreen sessionId={id} />
      </section>
      {/* PRG-06: the optional self-rating, asked again on the way out. */}
      <section aria-label="Your confidence" className="mt-6">
        <ConfidenceCheck sessionId={id} phase="after" />
      </section>
    </>
  );
}
