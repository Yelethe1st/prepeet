import { LiveScreen } from "@/features/live/LiveScreen";
import { PageHeader } from "@/shared/components";

/**
 * The live interview destination: information-architecture's
 * /candidate/session/[id], with the group prefix the app drops. RTC-01's
 * connection shell renders here; the full interview surface arrives with
 * RTC-06 on top of it.
 */
export default async function LivePage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <PageHeader title="Interview" />
      <section aria-label="Live interview" className="mt-6">
        <LiveScreen sessionId={id} />
      </section>
    </>
  );
}
