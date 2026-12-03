import { AuthColumn } from "@/features/auth/AuthColumn";
import { DataRequestsScreen } from "@/features/privacy/DataRequestsScreen";

/**
 * A person's data requests: SEC-07's status surface and the way to make a
 * request. Outside the practice shell, because a screening candidate has the
 * same rights and is kept out of the practice application (WEB-03).
 */
export default function DataRequestsPage() {
  return (
    <AuthColumn>
      <div className="mx-auto w-full max-w-[760px] py-8">
        <DataRequestsScreen />
      </div>
    </AuthColumn>
  );
}
