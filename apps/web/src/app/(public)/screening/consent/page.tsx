"use client";

import { useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { AuthColumn } from "@/features/auth/AuthColumn";
import { ConsentScreen } from "@/features/screening/ConsentScreen";

/**
 * The consent step after accepting: `/screening/consent?campaign=`. It needs
 * a signed-in candidate, which accepting made them, and it sits in the same
 * invitation-scoped column as the landing rather than in the practice shell
 * (WEB-03).
 */
function Consent() {
  const campaignId = useSearchParams().get("campaign") ?? "";
  if (campaignId === "") {
    return (
      <p role="alert" className="text-sm text-fg-2">
        This page needs the link from your invitation. Open the invitation email
        and follow it from there.
      </p>
    );
  }
  return <ConsentScreen campaignId={campaignId} />;
}

export default function ScreeningConsentPage() {
  return (
    <AuthColumn>
      <div className="mx-auto w-full max-w-[760px] py-8">
        <Suspense fallback={null}>
          <Consent />
        </Suspense>
      </div>
    </AuthColumn>
  );
}
