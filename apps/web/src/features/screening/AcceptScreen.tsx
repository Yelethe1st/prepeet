"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { CalendarX2, CircleCheck, Link2Off, Undo2 } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { ApiError } from "@/lib/api/client";
import {
  Badge,
  Banner,
  Button,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
} from "@/shared/components";
import {
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
  SurfaceState,
} from "@/shared/states";

import {
  acceptInvitation,
  declineInvitation,
  resolveInvitation,
  type InvitationView,
} from "./api";

/**
 * The invitation landing, ported from screens/invitation-accept.html.
 *
 * It departs from the prototype in one place, on purpose: the prototype asks
 * for consent on this page, with wording written into the screen. Consent is
 * asked on the next page instead, from the campaign's pinned disclosure. The
 * token is single use and accepting is what signs the candidate in, so the
 * disclosure is read as a signed-in candidate, where a refresh or a return
 * visit can still reach it; and every word agreed to comes from the published
 * artifact rather than from this file. DEC-33 records the choice.
 *
 * Nothing is consumed on arrival. Resolving only reads, so a link opened by a
 * mail scanner, or by the candidate to decide later, is still usable.
 */
export function AcceptScreen({ token }: { token: string }) {
  const resolved = useQuery({
    queryKey: ["screening-invitation", token],
    queryFn: () => resolveInvitation(token),
    enabled: token !== "",
    retry: false,
  });

  if (token === "") {
    return <InvalidLink />;
  }
  if (resolved.isPending) {
    return (
      <LoadingSurface label="your invitation">
        <SkeletonText width="75" />
        <SkeletonBlock />
      </LoadingSurface>
    );
  }
  if (resolved.isError) {
    if (resolved.error instanceof ApiError && resolved.error.status === 404) {
      return <InvalidLink />;
    }
    return (
      <ErrorState
        what="Your invitation could not be loaded"
        safe="The invitation itself is unaffected: nothing was accepted or declined."
        reference={
          resolved.error instanceof ApiError && resolved.error.requestId
            ? resolved.error.requestId
            : "none"
        }
        action={
          <Button type="button" onClick={() => void resolved.refetch()}>
            Try again
          </Button>
        }
      />
    );
  }
  if (resolved.data.status !== "live") {
    return <Ended view={resolved.data} />;
  }
  return (
    <Live
      token={token}
      view={resolved.data}
      onEnded={() => void resolved.refetch()}
    />
  );
}

/**
 * A token that names nothing. Deliberately says no more than that, because
 * the server answers a guess and a spent link the same way.
 */
function InvalidLink() {
  return (
    <SurfaceState
      role="alert"
      icon={Link2Off}
      heading="This invitation link is not valid"
    >
      <p>
        Check that the whole link from the email was opened. If it still does
        not work, reply to the email that invited you and ask for a new one.
      </p>
    </SurfaceState>
  );
}

/** The terminal outcomes, each with its own words and the employer to contact. */
const endings: Record<
  Exclude<InvitationView["status"], "live">,
  { heading: string; body: (employer: string) => string }
> = {
  expired: {
    heading: "This invitation has expired",
    body: (employer) =>
      `${employer} set a deadline and it has passed. Nothing was recorded and nothing was sent. Only ${employer} can send a new invitation, so reply to their email if you still want to be considered.`,
  },
  revoked: {
    heading: "This invitation was withdrawn",
    body: (employer) =>
      `${employer} withdrew it, so it can no longer be used. Nothing was recorded. Contact ${employer} if you think this is a mistake.`,
  },
  accepted: {
    heading: "You already accepted this invitation",
    body: (employer) =>
      `Sign in with the address the invitation was sent to and you can carry on. If you did not accept it, contact ${employer}.`,
  },
  declined: {
    heading: "You declined this invitation",
    body: (employer) =>
      `${employer} has been told. Declining carries no penalty and nothing was recorded. If you change your mind, contact ${employer}.`,
  },
  superseded: {
    heading: "A newer invitation replaced this one",
    body: (employer) =>
      `${employer} sent you a more recent invitation. Use the link in the latest email.`,
  },
};

function Ended({ view }: { view: InvitationView }) {
  const ending = endings[view.status as keyof typeof endings];
  return (
    <SurfaceState
      role="status"
      icon={view.status === "declined" ? Undo2 : CalendarX2}
      heading={ending.heading}
      actions={
        view.status === "accepted" ? (
          <ButtonLink href="/login" variant="primary">
            Sign in
          </ButtonLink>
        ) : null
      }
    >
      <p>{ending.body(view.employer)}</p>
    </SurfaceState>
  );
}

const deadline = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "long",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});

function Live({
  token,
  view,
  onEnded,
}: {
  token: string;
  view: InvitationView;
  onEnded: () => void;
}) {
  const router = useRouter();
  const [confirmingDecline, setConfirmingDecline] = useState(false);
  const [declined, setDeclined] = useState<InvitationView | null>(null);

  // A link that ended between reading and acting (revoked, or answered in
  // another tab) is shown as the ending it now has, not as an error.
  const endedOr = (error: Error) => {
    if (error instanceof ApiError && error.status === 409) {
      onEnded();
    }
  };
  const accept = useMutation({
    mutationFn: () => acceptInvitation(token),
    onSuccess: () => {
      router.push(`/screening/consent?campaign=${view.campaign_id}`);
    },
    onError: endedOr,
  });
  const decline = useMutation({
    mutationFn: () => declineInvitation(token),
    onSuccess: (answer) => setDeclined(answer),
    onError: endedOr,
  });

  if (declined) {
    return <Ended view={{ ...declined, status: "declined" }} />;
  }

  const failure = accept.error ?? decline.error;
  const busy = accept.isPending || decline.isPending;

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <Badge tone="primary">Screening</Badge>
        {view.expires_at ? (
          <Badge tone="warning">
            Open until {deadline.format(new Date(view.expires_at))}
          </Badge>
        ) : null}
      </div>
      <h1 className="font-display text-2xl tracking-[-0.02em]">
        {view.employer} invited you to a screening interview
      </h1>

      <div className="mt-5 space-y-4">
        <Card>
          <CardHeader>
            <h2 className="text-sm font-semibold">The role</h2>
          </CardHeader>
          <CardBody>
            <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-2 text-sm">
              <dt className="text-fg-3">Position</dt>
              <dd>{view.role ?? "Not named"}</dd>
              <dt className="text-fg-3">Employer</dt>
              <dd>{view.employer}</dd>
            </dl>
          </CardBody>
        </Card>

        <Card tone="accent">
          <CardHeader>
            <h2 className="text-sm font-semibold">What happens next</h2>
          </CardHeader>
          <CardBody>
            <ol className="list-decimal space-y-2 pl-5 text-sm leading-[1.55] text-fg-2">
              <li>
                Accepting signs you in with the address this invitation was sent
                to. If you have no Prepeet account, one is made for you.
              </li>
              <li>
                You then read exactly what {view.employer} will receive, how
                long it is kept and who decides, and give or refuse each
                consent, before anything is recorded.
              </li>
              <li>
                Nothing from your own practice sessions ever reaches an
                employer.
              </li>
            </ol>
          </CardBody>
        </Card>

        {failure && !(failure instanceof ApiError && failure.status === 409) ? (
          <Banner tone="danger">{failure.message}</Banner>
        ) : null}

        {confirmingDecline ? (
          <Card>
            <CardBody>
              <h2 className="text-sm font-semibold">
                Decline this screening invitation?
              </h2>
              <p className="mt-1 text-sm leading-[1.55] text-fg-2">
                {view.employer} will be told you declined, and this link stops
                working. It carries no penalty. If you only need more time, keep
                the invitation and come back before it closes.
              </p>
              <div className="mt-4 flex flex-wrap gap-2">
                <Button
                  type="button"
                  variant="danger"
                  disabled={busy}
                  onClick={() => decline.mutate()}
                >
                  Yes, decline
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => setConfirmingDecline(false)}
                >
                  Keep the invitation
                </Button>
              </div>
            </CardBody>
          </Card>
        ) : (
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="lg"
              disabled={busy}
              onClick={() => accept.mutate()}
            >
              <CircleCheck aria-hidden className="size-4" />
              Accept and continue
            </Button>
            <Button
              type="button"
              size="lg"
              variant="secondary"
              disabled={busy}
              onClick={() => setConfirmingDecline(true)}
            >
              Decline this invitation
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}
