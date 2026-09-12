import { DeliveryScreen } from "@/features/delivery/DeliveryScreen";
import { PageHeader } from "@/shared/components";

/**
 * The delivery destination: information-architecture's
 * /candidate/session/[id]/delivery. Measurements, the ten dimensions,
 * the priorities and the drills, every number the calculator's.
 */
export default async function DeliveryPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <>
      <PageHeader
        title="Delivery"
        description="How the answers landed on a listener: measured from what you said and when, judged dimension by dimension, never added up."
      />
      <section aria-label="Delivery" className="mt-6">
        <DeliveryScreen sessionId={id} />
      </section>
    </>
  );
}
