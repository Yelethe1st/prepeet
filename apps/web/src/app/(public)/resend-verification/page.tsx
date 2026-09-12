"use client";

import { useRouter } from "next/navigation";

import { AuthCard } from "@/features/auth/AuthCard";
import { AuthColumn } from "@/features/auth/AuthColumn";
import { RequestEmailForm } from "@/features/auth/RequestEmailForm";
import { rememberSentEmail } from "@/features/auth/sentEmail";
import { requestTokenEmail } from "@/lib/auth/api";

/**
 * Asks for a fresh verification link.
 *
 * The route DEC-25 left open. Verification gates every action whose cost falls
 * on somebody else, and until this existed there was nowhere for a refusal to
 * send anybody: an expired link offered "back to sign in" as its only way
 * forward, which is where the person had just come from.
 *
 * Public, and the same shape as the recovery request, because the two people
 * who arrive here are a person holding a dead link who may not be signed in and
 * a person who was just refused and is. The server answers 202 whatever the
 * address, so a public form here reveals nothing about who holds an account.
 *
 * The page owns routing and nothing else. The address travels through session
 * storage rather than the URL, so it reaches neither browser history nor a
 * server log.
 */
export default function ResendVerificationPage() {
  const router = useRouter();

  return (
    <AuthColumn>
      <AuthCard wide title="Confirm your email address">
        <RequestEmailForm
          kind="verify_email"
          request={requestTokenEmail}
          onSent={(email) => {
            rememberSentEmail({ kind: "verify_email", email });
            router.push("/check-email");
          }}
        />
      </AuthCard>
    </AuthColumn>
  );
}
