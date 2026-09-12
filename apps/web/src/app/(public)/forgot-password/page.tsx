"use client";

import { useRouter } from "next/navigation";

import { AuthCard } from "@/features/auth/AuthCard";
import { AuthColumn } from "@/features/auth/AuthColumn";
import { RequestEmailForm } from "@/features/auth/RequestEmailForm";
import { ResetGuidance } from "@/features/auth/ResetGuidance";
import { rememberSentEmail } from "@/features/auth/sentEmail";
import { requestTokenEmail } from "@/lib/auth/api";
import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { Icon } from "@/shared/components";

/**
 * The recovery request, ported from screens/forgot-password.html.
 *
 * The page owns routing and nothing else: on success it remembers what was
 * sent, for the check-email screen, and goes there. The address travels
 * through session storage rather than the URL, so it reaches neither browser
 * history nor a server log.
 */
export default function ForgotPasswordPage() {
  const router = useRouter();

  return (
    <AuthColumn
      action={
        // The prototype's one `.auth-top` action. This screen is a detour from
        // signing in rather than somewhere anybody meant to end up, so the way
        // back belongs where somebody looks for it.
        <Link
          href="/login"
          className="inline-flex items-center gap-2 text-xs font-semibold text-fg-2 hover:text-fg"
        >
          <Icon glyph={ArrowLeft} size="sm" />
          Back to sign in
        </Link>
      }
    >
      <AuthCard wide title="Reset your password">
        <RequestEmailForm
          kind="password_reset"
          request={requestTokenEmail}
          onSent={(email) => {
            rememberSentEmail({ kind: "password_reset", email });
            router.push("/check-email");
          }}
        />
        <ResetGuidance />
      </AuthCard>
    </AuthColumn>
  );
}
