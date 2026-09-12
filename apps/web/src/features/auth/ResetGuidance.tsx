"use client";

import { KeyRound, Shield, UserRoundPlus, WandSparkles } from "lucide-react";
import Link from "next/link";

import { ButtonLink, Icon } from "@/shared/components";

import { lifetimePhrase } from "./lifetimes";
import { useOAuthProviders } from "./useOAuthProviders";

/**
 * Everything screens/forgot-password.html puts below the form.
 *
 * The port had a heading, a field and a button. The prototype's screen is
 * mostly explanation, and the explanation is the screen: somebody arrives here
 * already locked out and slightly worried, and each section answers a question
 * they are about to ask. What the email looks like, so they can find it. How
 * long they have. Why nothing arrived. What to do if they never had a password
 * to begin with.
 *
 * Three things differ from the prototype, each because the product differs.
 * The window is the server's rather than the prototype's hour, per DEC-28. The
 * subject line is the one the template actually sends, "Reset your password",
 * rather than the prototype's invented "Set a new Prepeet password": naming the
 * wrong subject is worse than naming none, because somebody searches for it.
 * And the sender address is not named at all, because no production provider is
 * chosen yet, so any address here would be a guess somebody relies on.
 */

/**
 * One step of "what happens after you press that button".
 *
 * The prototype's `.timeline`: a 2px rule down the left, a 10px marker per
 * item, and `.done` filling that marker with the primary colour. Only the
 * first step is done, because pressing the button is the only thing that has
 * happened; the other two are what the person does next.
 */
function Step({
  title,
  done,
  children,
}: {
  title: string;
  done?: boolean;
  children: string;
}) {
  return (
    <li className="relative text-sm">
      <span
        aria-hidden="true"
        className={[
          "absolute top-[5px] -left-[22px] size-2.5 rounded-pill border-2",
          done
            ? "border-primary bg-primary"
            : "border-border-strong bg-surface",
        ].join(" ")}
      />
      <p className="font-semibold text-fg">{title}</p>
      <p className="mt-1.5 text-xs leading-[1.5] text-fg-2">{children}</p>
    </li>
  );
}

export function ResetGuidance() {
  const providers = useOAuthProviders();
  const hasSingleSignOn = (providers.data?.providers.length ?? 0) > 0;

  return (
    <div>
      <section
        aria-labelledby="what-happens"
        className="mt-6 rounded-lg border border-border bg-surface-2 p-4"
      >
        <h2 className="mb-3 text-sm font-semibold" id="what-happens">
          What happens after you press that button
        </h2>
        <ol className="relative flex flex-col gap-[18px] pl-[26px] before:absolute before:top-1.5 before:bottom-1.5 before:left-2 before:w-0.5 before:bg-border before:content-['']">
          <Step done title="We send one email">
            Its subject is “Reset your password”. It arrives within a minute in
            almost every case.
          </Step>
          <Step
            title={`You open the link within ${lifetimePhrase("password_reset")}`}
          >
            The link is tied to your address and stops working the moment it is
            used, or when the time is up, whichever comes first.
          </Step>
          <Step title="You choose a new password">
            Setting a new password signs out every other device, including any
            interview you left running elsewhere.
          </Step>
        </ol>
      </section>

      {hasSingleSignOn ? (
        // Only when this deployment has a provider. The prototype names
        // Google, Microsoft and Okta outright, which on a deployment with none
        // configured is telling somebody to go back and press a button that is
        // not on the screen.
        <div className="mt-[18px] flex gap-3 rounded-lg border border-info-border bg-info-soft p-4">
          <span className="mt-0.5 text-info-fg">
            <Icon glyph={KeyRound} />
          </span>
          <div>
            <strong className="text-sm">Signed up with a provider?</strong>
            <p className="mt-1 text-xs leading-[1.5] text-fg-2">
              Then you have no Prepeet password to reset, because your provider
              holds it. Go back and use the single sign-on button instead.
            </p>
            <div className="mt-2.5">
              <ButtonLink href="/login" variant="secondary" size="sm">
                Use single sign-on
              </ButtonLink>
            </div>
          </div>
        </div>
      ) : null}

      <div className="mt-3 flex gap-3 rounded-lg border border-border bg-surface-2 p-4">
        <span className="mt-0.5 text-fg-3">
          <Icon glyph={Shield} />
        </span>
        <p className="text-xs leading-[1.5] text-fg-2">
          For your safety we show the same confirmation whether or not an
          account exists at that address. If nothing arrives, it may simply mean
          you registered with a different email.
        </p>
      </div>

      <hr className="my-[22px] border-border" />

      <ul className="flex flex-col gap-2 text-sm">
        <li className="flex items-center gap-2">
          <span className="text-fg-3">
            <Icon glyph={WandSparkles} size="sm" />
          </span>
          <Link href="/magic-link">
            Send me a one-time sign-in link instead
          </Link>
        </li>
        <li className="flex items-center gap-2">
          <span className="text-fg-3">
            <Icon glyph={KeyRound} size="sm" />
          </span>
          {/*
            "from my authenticator" in the prototype, which would be wrong
            here: the six digits arrive by email, and an authenticator app is
            not something this product has.
          */}
          <Link href="/otp">Email me a six-digit code instead</Link>
        </li>
        <li className="flex items-center gap-2">
          <span className="text-fg-3">
            <Icon glyph={UserRoundPlus} size="sm" />
          </span>
          <Link href="/register">I do not have an account yet</Link>
        </li>
      </ul>
    </div>
  );
}
