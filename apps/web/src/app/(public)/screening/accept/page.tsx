"use client";

import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { AuthColumn } from "@/features/auth/AuthColumn";
import { AcceptScreen } from "@/features/screening/AcceptScreen";

/**
 * Where the invitation email lands: `/screening/accept?token=`, the link
 * invitations_adapter.go builds. information-architecture.md names
 * `/invite/[token]`; the email is what candidates actually hold, so the page
 * lives where it points.
 *
 * Outside the candidate shell on purpose. WEB-03 scopes a screening candidate
 * to their invitation, and the shell is the practice application's.
 */
function Accept() {
  const token = useSearchParams().get("token") ?? "";
  return <AcceptScreen token={token} />;
}

export default function ScreeningAcceptPage() {
  return (
    <AuthColumn>
      <div className="mx-auto w-full max-w-[760px] py-8">
        <Suspense fallback={null}>
          <Accept />
        </Suspense>
      </div>
    </AuthColumn>
  );
}
