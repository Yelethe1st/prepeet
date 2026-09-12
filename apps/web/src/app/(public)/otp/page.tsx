"use client";

import { AuthColumn } from "@/features/auth/AuthColumn";
import { OtpScreen } from "@/features/auth/OtpScreen";

/**
 * The one-time-code route.
 *
 * The layout and nothing else. Everything a person interacts with, including
 * the heading, is in OtpScreen, because the heading depends on which half of
 * the flow is showing and the route cannot see that.
 */
export default function OtpPage() {
  return (
    <AuthColumn>
      <OtpScreen />
    </AuthColumn>
  );
}
