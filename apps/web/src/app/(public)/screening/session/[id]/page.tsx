import { AuthColumn } from "@/features/auth/AuthColumn";
import { LiveScreen, screeningLive } from "@/features/live/LiveScreen";

/**
 * The screening live room: the same room as practice, told to speak to the
 * screening routes, so it never reaches a practice route and a practice
 * route never reaches it (IAM-06). Outside the practice shell (WEB-03).
 */
export default async function ScreeningLivePage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <AuthColumn>
      <section
        aria-label="Live interview"
        className="mx-auto w-full max-w-[960px] py-8"
      >
        <LiveScreen sessionId={id} routes={screeningLive} />
      </section>
    </AuthColumn>
  );
}
