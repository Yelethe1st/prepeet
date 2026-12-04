import { AuthColumn } from "@/features/auth/AuthColumn";
import { DataRequestsScreen } from "@/features/privacy/DataRequestsScreen";
import { ImprovementConsents } from "@/features/privacy/ImprovementConsents";

/**
 * A person's data requests: SEC-07's status surface and the way to make a
 * request. Outside the practice shell, because a screening candidate has the
 * same rights and is kept out of the practice application (WEB-03).
 *
 * The improvement consents sit here too, because the prepare screen promises
 * a change of mind "in privacy settings" (SEC-04). They render only for
 * somebody who has practice to consent about.
 */
export default function DataRequestsPage() {
  return (
    <AuthColumn>
      <div className="mx-auto w-full max-w-[760px] py-8">
        <div className="space-y-6">
          <DataRequestsScreen />
          <ImprovementConsents />
        </div>
      </div>
    </AuthColumn>
  );
}
