import { PrepareScreen } from "@/features/prepare/PrepareScreen";
import { PageHeader } from "@/shared/components";

/**
 * The prepare destination: information-architecture's
 * /candidate/session/[id]/prepare, with the group prefix the app drops.
 * The page's whole job is handing the session id to the screen.
 */
export default async function PreparePage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <PageHeader
        title="Prepare"
        description="Read the brief, check your microphone, then start when you are ready. Nothing is recorded until you press start."
      />
      <section aria-label="Preparation" className="mt-6">
        <PrepareScreen sessionId={id} />
      </section>
    </>
  );
}
