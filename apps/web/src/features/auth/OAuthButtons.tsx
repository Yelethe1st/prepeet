"use client";

import { useMutation } from "@tanstack/react-query";

import { startOAuth } from "@/lib/auth/api";
import { Button } from "@/shared/components";

import { useOAuthProviders } from "./useOAuthProviders";

/**
 * A button per configured sign-in provider: IAM-08.
 *
 * Drawn from the server's list rather than hard-coded, which is the point of
 * the sixth criterion: adding a provider is configuration and a deployment
 * rather than a release here as well as in the service.
 *
 * A deployment with none configured renders nothing at all, not an empty
 * heading or a divider with nothing above it. The prototype's "or sign in with
 * email" rule only exists when there is something to be an alternative to.
 *
 * While the list is loading it draws placeholders, as login.html does. A row of
 * buttons that appears a beat after somebody has started typing their password
 * moves the form under their hands, and a person who never saw the options
 * cannot know they were offered. The placeholders reserve the space and say
 * what is being waited for.
 */

/**
 * The brand mark beside each label.
 *
 * The providers' own logos, drawn as inline SVG. The port had a coloured
 * square with the first letter of the label in it, which is a placeholder
 * standing where the one thing on the button people actually recognise should
 * be: nobody reads "Continue with Google", they look for the G.
 *
 * Inline rather than fetched, because the CSP admits no external images and a
 * sign-in button that waits on a network request for its logo is the loading
 * state this screen is trying not to have.
 *
 * Both are each provider's published sign-in mark, used at their own colours
 * and unmodified, which is what their brand guidelines ask of a button that
 * says "continue with" them.
 */
function GoogleMark() {
  return (
    <svg viewBox="0 0 48 48" className="size-[18px]" aria-hidden="true">
      <path
        fill="#EA4335"
        d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
      />
      <path
        fill="#4285F4"
        d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
      />
      <path
        fill="#FBBC05"
        d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
      />
      <path
        fill="#34A853"
        d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
      />
    </svg>
  );
}

function MicrosoftMark() {
  return (
    <svg viewBox="0 0 23 23" className="size-[18px]" aria-hidden="true">
      <path fill="#F25022" d="M1 1h10v10H1z" />
      <path fill="#7FBA00" d="M12 1h10v10H12z" />
      <path fill="#00A4EF" d="M1 12h10v10H1z" />
      <path fill="#FFB900" d="M12 12h10v10H12z" />
    </svg>
  );
}

const BRAND_MARKS: Record<string, () => React.ReactElement> = {
  google: GoogleMark,
  microsoft: MicrosoftMark,
};

/**
 * A provider this build has never heard of still gets a mark, from the first
 * letter of its label. A hardcoded list that silently omitted one would be the
 * opposite of drawing the buttons from the server's answer.
 */
function Mark({ provider }: { provider: { id: string; label: string } }) {
  const Known = BRAND_MARKS[provider.id];

  // Decorative, and hidden from assistive technology whichever it is: the
  // button already says "Continue with Google", and a screen reader announcing
  // the logo as well is worse rather than more informative.
  return (
    <span
      data-provider-mark
      aria-hidden="true"
      className="grid size-[18px] flex-none place-items-center"
    >
      {Known ? (
        <Known />
      ) : (
        <span className="grid size-[18px] place-items-center rounded-[4px] bg-surface-2 text-[10px] font-extrabold text-fg-2">
          {(provider.label.trim()[0] ?? "?").toUpperCase()}
        </span>
      )}
    </span>
  );
}

export function OAuthButtons({ redirectTo }: { redirectTo?: string }) {
  const providers = useOAuthProviders();

  const begin = useMutation({
    mutationFn: (provider: string) => startOAuth(provider, redirectTo),
    onSuccess: (start) => {
      // A full navigation rather than a router push: the destination is the
      // provider's origin, which the application router cannot route to.
      window.location.assign(start.authorization_url);
    },
  });

  // Placeholders only until the first attempt has failed, not for as long as
  // the query is pending. react-query keeps retrying, so isPending alone stays
  // true through every retry and a person whose API is unreachable would watch
  // skeleton buttons for as long as they cared to look.
  //
  // A provider list that is not answering is one we should stop promising. The
  // form beneath is fully usable, and no buttons is the honest state.
  if (providers.isPending && providers.failureCount === 0) {
    return (
      <div className="mb-6" aria-busy="true">
        <p className="sr-only">Checking which sign-in options are available…</p>
        <div className="flex flex-col gap-2">
          {[0, 1].map((slot) => (
            <div
              key={slot}
              className="h-10 rounded-md bg-surface-2"
              aria-hidden="true"
            />
          ))}
        </div>
      </div>
    );
  }

  const configured = providers.data?.providers ?? [];
  // Once the answer is known and empty, the placeholders go entirely. Leaving
  // them up would be a promise of something that is not coming.
  if (configured.length === 0) return null;

  return (
    <div className="mb-6">
      <div className="flex flex-col gap-2">
        {configured.map((provider) => (
          <Button
            key={provider.id}
            variant="secondary"
            block
            // `.oauth-btn` left-aligns its content and widens the gap to 12px,
            // so the marks line up down the column and the three labels start
            // at the same x rather than each floating at its own offset.
            align="start"
            busy={begin.isPending && begin.variables === provider.id}
            busyLabel={`Opening ${provider.label}…`}
            onClick={() => begin.mutate(provider.id)}
          >
            <Mark provider={provider} />
            {/*
              Wrapping allowed, against `.btn`'s nowrap. At 200% text in a
              320px viewport "Continue with Microsoft" on one line is wider
              than the screen, and the document then scrolls sideways, which
              WCAG 1.4.4 counts as a loss of content. The button grows instead.
            */}
            <span className="text-left whitespace-normal">
              Continue with {provider.label}
            </span>
          </Button>
        ))}
      </div>

      {begin.isError && (
        // Named, and not fatal: the form below still works, so this says what
        // failed rather than taking the screen over.
        <p className="mt-2 text-xs text-danger-fg" role="alert">
          That provider could not be reached. Sign in with your email and
          password below.
        </p>
      )}

      {/* `.or`: 11px, 700, 0.1em of tracking, with a rule either side. */}
      <p className="mt-6 flex items-center gap-3 text-2xs font-bold tracking-[0.1em] text-fg-3 uppercase">
        <span className="h-px flex-1 bg-border" />
        or sign in with email
        <span className="h-px flex-1 bg-border" />
      </p>
    </div>
  );
}
