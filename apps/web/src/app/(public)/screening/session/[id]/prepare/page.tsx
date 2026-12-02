import { AuthColumn } from "@/features/auth/AuthColumn";
import { ScreeningPrepareScreen } from "@/features/prepare/ScreeningPrepareScreen";

/**
 * The screening prepare destination: information-architecture's
 * /candidate/session/[id]/prepare for a screening candidate, kept beside the
 * invitation and consent pages and outside the practice shell (WEB-03). The
 * page's whole job is handing the session id to the screen.
 */
export default async function ScreeningPreparePage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <AuthColumn>
      <div className="mx-auto w-full max-w-[760px] py-8">
        <ScreeningPrepareScreen sessionId={id} />
      </div>
    </AuthColumn>
  );
}
