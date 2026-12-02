"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { CalendarX2, LogIn, PlayCircle, SearchX, Send } from "lucide-react";
import { useState } from "react";

import { ApiError } from "@/lib/api/client";
import { stashGrant } from "@/lib/rtc/grant";
import {
  Badge,
  Button,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
} from "@/shared/components";
import {
  DelayedState,
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
  SurfaceState,
} from "@/shared/states";

import { realRunners, type CheckRunners } from "./checks";
import { DeviceCheck } from "./DeviceCheck";
import { startBlocker, type CheckStatus, type Checks } from "./gate";
import {
  getScreeningSession,
  listAccommodations,
  requestAccommodation,
  startScreeningInterview,
  type Accommodation,
  type Adjustment,
  type ScreeningSession,
} from "./screeningApi";

/**
 * The screening prepare screen: SCR-06's "before and during preparation",
 * and the screening half of SES-03.
 *
 * It differs from the practice prepare screen in what it leaves out as much
 * as what it adds. There is no consent here, because consent was given on
 * the disclosure screen against the employer's own words and recorded with
 * the session. There is no brief of what will be assessed, because the
 * campaign's rubric belongs to the hiring team. Start is the screening
 * route's, never practice's (IAM-06): it reserves the employer's quota and
 * opens the session, so it is offered only once the microphone works, and
 * the grant it returns is handed to the screening live room.
 */

/** Where a session is after it began, so the screen can say so plainly. */
const underway = new Set(["connecting", "in_progress", "reconnecting"]);
const submitted = new Set([
  "finalizing",
  "evaluating",
  "review_ready",
  "archived",
]);

export function ScreeningPrepareScreen({
  sessionId,
  runners = realRunners,
}: {
  sessionId: string;
  runners?: CheckRunners;
}) {
  const session = useQuery({
    queryKey: ["screening-session", sessionId],
    queryFn: () => getScreeningSession(sessionId),
    retry: false,
    // Readiness arrives from the worker, not from anything done here.
    refetchInterval: (query) =>
      query.state.data?.state === "composing" ? 2500 : false,
  });

  if (session.isPending) {
    return (
      <LoadingSurface label="your interview">
        <SkeletonText width="50" />
        <SkeletonBlock />
      </LoadingSurface>
    );
  }
  if (session.isError) {
    return (
      <Unavailable error={session.error} retry={() => void session.refetch()} />
    );
  }

  const view = session.data;
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Badge tone="primary">Screening</Badge>
      </div>
      <div>
        <h1 className="font-display text-2xl tracking-[-0.02em]">
          Your interview with {view.employer}
        </h1>
        {view.role ? (
          <p className="mt-1.5 text-sm text-fg-2">{view.role}</p>
        ) : null}
      </div>
      <Phase view={view} runners={runners} />
    </div>
  );
}

/** What the screen shows for where the session is. */
function Phase({
  view,
  runners,
}: {
  view: ScreeningSession;
  runners: CheckRunners;
}) {
  if (view.state === "composing") {
    return (
      <>
        <DelayedState what="Your interview is being prepared">
          <p>This page updates itself the moment it is ready.</p>
        </DelayedState>
        <Adjustments campaignId={view.campaign_id} />
      </>
    );
  }
  if (view.state === "composition_failed") {
    return (
      <ErrorState
        what="Your interview could not be prepared"
        safe={`Nothing was recorded and your consent stands. Only ${view.employer} can invite you to try again, so contact them and quote the reference.`}
        reference={view.failure_code ?? "none"}
        action={null}
      />
    );
  }
  if (view.state === "expired") {
    return (
      <SurfaceState
        role="status"
        icon={CalendarX2}
        heading="This interview expired before it started"
      >
        <p>
          Nothing was recorded. Only {view.employer} can invite you to take it
          again, so contact them if you still want to be considered.
        </p>
      </SurfaceState>
    );
  }
  if (underway.has(view.state)) {
    return (
      <SurfaceState
        role="status"
        icon={PlayCircle}
        heading="This interview has already begun"
      >
        <p>
          It can only be continued from the connection that started it. If you
          were cut off, contact {view.employer}.
        </p>
      </SurfaceState>
    );
  }
  if (submitted.has(view.state)) {
    return (
      <SurfaceState
        role="status"
        icon={Send}
        heading="Your interview has been submitted"
        actions={
          <ButtonLink
            href={`/screening/session/${view.session_id}/complete`}
            variant="primary"
          >
            See your receipt
          </ButtonLink>
        }
      >
        <p>
          {view.employer} has it, and a named person there decides what happens
          next. There is nothing more to do here.
        </p>
      </SurfaceState>
    );
  }
  if (view.state !== "ready") {
    return (
      <SurfaceState
        role="status"
        icon={CalendarX2}
        heading="This interview cannot be prepared"
      >
        <p>
          It is not in a state that can be started. Contact {view.employer} if
          you expected to take it.
        </p>
      </SurfaceState>
    );
  }
  return <Ready view={view} runners={runners} />;
}

function Ready({
  view,
  runners,
}: {
  view: ScreeningSession;
  runners: CheckRunners;
}) {
  const [checks, setChecks] = useState<Checks>(() => ({
    mic: "pending",
    speaker: "pending",
    net: "pending",
    browser: runners.browser(),
  }));
  const onCheck = (check: keyof Checks, status: CheckStatus) =>
    setChecks((previous) => ({ ...previous, [check]: status }));
  const router = useRouter();

  // Consent was given and recorded before this session existed, so the only
  // gates left are the ones the device check owns.
  const blocked = startBlocker(checks, true);

  // Start, stash the one-use grant for the live route, go. The grant lives
  // in session storage for one navigation and is consumed on arrival.
  const start = useMutation({
    mutationFn: () => startScreeningInterview(view.session_id),
    onSuccess: (started) => {
      stashGrant({
        sessionId: view.session_id,
        url: started.realtime.url,
        room: started.realtime.room,
        token: started.realtime.token,
        expiresAt: started.realtime.expires_at,
      });
      router.push(`/screening/session/${view.session_id}`);
    },
  });

  return (
    <>
      <Card tone="accent">
        <CardBody>
          <p className="text-sm leading-[1.55] text-fg-2">
            Nothing is recorded until you press start. Find somewhere you can
            talk out loud without being interrupted. A pause to think costs you
            nothing: the interviewer waits through silence.
          </p>
        </CardBody>
      </Card>

      <DeviceCheck checks={checks} onCheck={onCheck} runners={runners} />

      <Adjustments campaignId={view.campaign_id} />

      <Card>
        <CardHeader>
          <h2 className="text-sm font-semibold">Start</h2>
        </CardHeader>
        <CardBody>
          <Button
            type="button"
            size="lg"
            disabled={blocked !== null || start.isPending}
            busy={start.isPending}
            aria-describedby="start-state"
            onClick={() => start.mutate()}
          >
            Start interview
          </Button>
          <p id="start-state" className="mt-2 text-sm text-fg-2">
            {blocked
              ? blocked.message
              : "Ready. Starting begins recording, exactly as you consented."}
          </p>
          {start.isError ? (
            <p role="alert" className="mt-2 text-sm font-semibold text-danger">
              {start.error instanceof ApiError
                ? start.error.message
                : "Starting did not work. Nothing was recorded; try again."}
            </p>
          ) : null}
        </CardBody>
      </Card>
    </>
  );
}

/**
 * The fixed vocabulary, worded for the candidate. A label and what it does,
 * never a field for why: the server has nowhere to put a reason, and the
 * screen does not offer one.
 */
const adjustments: { adjustment: Adjustment; label: string; hint: string }[] = [
  {
    adjustment: "captions",
    label: "Live captions",
    hint: "Every question appears as text while it is spoken.",
  },
  {
    adjustment: "push_to_talk",
    label: "Push to talk",
    hint: "Hold a key while you answer instead of leaving the microphone open.",
  },
  {
    adjustment: "extra_time",
    label: "Extra thinking time",
    hint: "The interviewer waits longer through silence before moving on.",
  },
  {
    adjustment: "alternative_path",
    label: "A way to take part without speaking",
    hint: "For when a voice interview is not accessible to you.",
  },
];

const stateWords: Record<Accommodation["state"], string> = {
  requested: "Asked for, waiting for an answer",
  granted: "Granted",
  declined: "Declined",
};

function Adjustments({ campaignId }: { campaignId: string }) {
  const client = useQueryClient();
  const requests = useQuery({
    queryKey: ["screening-accommodations", campaignId],
    queryFn: () => listAccommodations(campaignId),
  });
  const ask = useMutation({
    mutationFn: (adjustment: Adjustment) =>
      requestAccommodation(campaignId, adjustment),
    onSuccess: () =>
      void client.invalidateQueries({
        queryKey: ["screening-accommodations", campaignId],
      }),
  });

  // The latest request per adjustment is its standing; an adjustment with
  // one is not offered again, since asking twice changes nothing.
  const standing = new Map<Adjustment, Accommodation>();
  for (const request of requests.data ?? []) {
    standing.set(request.adjustment, request);
  }

  return (
    <section aria-label="Adjustments">
      <Card>
        <CardHeader>
          <h2 className="text-sm font-semibold">Adjustments</h2>
        </CardHeader>
        <CardBody>
          <p className="text-sm leading-[1.55] text-fg-2">
            Ask for any of these before you start. The hiring team sees which
            one you asked for so they can grant it. You are never asked why.
          </p>
          <ul className="mt-3 space-y-2">
            {adjustments.map(({ adjustment, label, hint }) => {
              const asked = standing.get(adjustment);
              return (
                <li
                  key={adjustment}
                  className="flex flex-wrap items-center gap-3 rounded-md border border-border px-3 py-2"
                >
                  <span className="flex-1">
                    <span className="block text-sm font-semibold">{label}</span>
                    <span className="block text-sm text-fg-2">{hint}</span>
                  </span>
                  {asked ? (
                    <Badge
                      tone={
                        asked.state === "granted"
                          ? "success"
                          : asked.state === "declined"
                            ? "neutral"
                            : "info"
                      }
                    >
                      {stateWords[asked.state]}
                    </Badge>
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      aria-label={`Ask for ${label.toLowerCase()}`}
                      disabled={requests.isPending || ask.isPending}
                      onClick={() => ask.mutate(adjustment)}
                    >
                      Ask for this
                    </Button>
                  )}
                </li>
              );
            })}
          </ul>
          {ask.isError ? (
            <p role="alert" className="mt-3 text-sm font-semibold text-danger">
              {ask.error instanceof ApiError
                ? ask.error.message
                : "That could not be sent. Nothing changed; try again."}
            </p>
          ) : null}
        </CardBody>
      </Card>
    </section>
  );
}

/** Why the session cannot be shown, each with its own way forward. */
function Unavailable({ error, retry }: { error: Error; retry: () => void }) {
  const status = error instanceof ApiError ? error.status : 0;
  if (status === 401) {
    return (
      <SurfaceState
        role="status"
        icon={LogIn}
        heading="Sign in to continue"
        actions={
          <ButtonLink href="/login" variant="primary">
            Sign in
          </ButtonLink>
        }
      >
        <p>Sign in with the address your invitation was sent to.</p>
      </SurfaceState>
    );
  }
  if (status === 404) {
    // The same answer for somebody else's session as for none at all.
    return (
      <SurfaceState
        role="status"
        icon={SearchX}
        heading="There is no interview here for this account"
      >
        <p>
          You may be signed in with a different address from the one invited.
          Open the link in your invitation email to continue.
        </p>
      </SurfaceState>
    );
  }
  return (
    <ErrorState
      what="Your interview could not be loaded"
      safe="The interview itself is unaffected, and nothing has been recorded."
      reference={
        error instanceof ApiError && error.requestId ? error.requestId : "none"
      }
      action={
        <Button type="button" onClick={retry}>
          Try again
        </Button>
      }
    />
  );
}
