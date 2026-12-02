import { AuthColumn } from "@/features/auth/AuthColumn";
import { ReceiptScreen } from "@/features/screening/ReceiptScreen";

/**
 * The screening receipt: where the live room lands once the interview is
 * submitted, kept beside the other invitation-scoped pages and outside the
 * practice shell (WEB-03). The page's whole job is handing over the id.
 */
export default async function ScreeningReceiptPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = await params;
  return (
    <AuthColumn>
      <div className="mx-auto w-full max-w-[760px] py-8">
        <ReceiptScreen sessionId={id} />
      </div>
    </AuthColumn>
  );
}
