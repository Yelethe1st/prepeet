import { ReviewScreen } from "@/features/review/ReviewScreen";
import { PageHeader } from "@/shared/components";

/**
 * The coaching destination: information-architecture's
 * /candidate/session/[id]/review. The record lives at results; this page
 * is the work that follows from it.
 */
export default async function ReviewPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <PageHeader
        title="Coaching review"
        description="What to change and how, built only from what you actually said. The outcome itself never changes; this is the work that follows from it."
      />
      <section aria-label="Coaching review" className="mt-6">
        <ReviewScreen sessionId={id} />
      </section>
    </>
  );
}
