"use client";

import { useQuery } from "@tanstack/react-query";
import { LogIn, SearchX, Undo2 } from "lucide-react";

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
  fetchScreeningResult,
  getScreeningSession,
  type ScreeningResult,
  type ScreeningSessionView,
} from "./api";

/**
 * The screening receipt, ported from the screen state of
 * screens/candidate-session-complete.html.
 *
 * It departs from the prototype in one place. The prototype shows no result
 * for any screening interview; ADR-0020 makes that the jurisdiction's call,
 * and getScreeningResult has already filtered the response to the level the
 * campaign's determination permits. So the screen renders exactly what it is
 * given and names the level, from a submission confirmation alone up to the
 * candidate's own evidence with a band. It adds nothing: coaching, a
 * recommendation and comparison have no fields in the response and no words
 * here, so no level and no bug in this file can show them.
 */

/** States past the seal: the interview is with the hiring team. */
const submittedStates = new Set([
  "finalizing",
  "evaluating",
  "review_ready",
  "archived",
]);
/** States where processing failed after the candidate finished. */
const failedStates = new Set(["finalization_failed", "evaluation_failed"]);

export function ReceiptScreen({ sessionId }: { sessionId: string }) {
  const session = useQuery({
    queryKey: ["screening-session", sessionId],
    queryFn: () => getScreeningSession(sessionId),
    retry: false,
    // Sealing hands over to evaluation without the candidate doing anything,
    // so the read follows it rather than freezing on the first answer.
    refetchInterval: (query) =>
      query.state.data?.state === "finalizing" ? 2500 : false,
  });

  if (session.isPending) {
    return (
      <LoadingSurface label="your receipt">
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
  if (failedStates.has(view.state)) {
    return (
      <ErrorState
        what="Your interview could not be processed"
        safe={`Something went wrong on our side after you finished. Nothing you did caused this. Quote the reference if you contact ${view.employer}.`}
        reference={view.failure_code ?? view.session_id}
        action={null}
      />
    );
  }
  if (!submittedStates.has(view.state)) {
    return (
      <SurfaceState
        role="status"
        icon={Undo2}
        heading="This interview has not been submitted"
        actions={
          <ButtonLink
            href={`/screening/session/${view.session_id}/prepare`}
            variant="primary"
          >
            Go to your interview
          </ButtonLink>
        }
      >
        <p>
          There is no receipt until the interview is finished and submitted.
        </p>
      </SurfaceState>
    );
  }
  return <Submitted view={view} />;
}

function Submitted({ view }: { view: ScreeningSessionView }) {
  const result = useQuery({
    queryKey: ["screening-result", view.session_id],
    queryFn: () => fetchScreeningResult(view.session_id),
    retry: false,
  });

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <Badge tone="primary">Screening</Badge>
      </div>
      <h1 className="font-display text-2xl tracking-[-0.02em]">
        Screening submitted
      </h1>
      <Banner tone="success">
        <strong>Submitted to {view.employer}.</strong> Your answers are with the
        hiring team. There is nothing else for you to do.
      </Banner>

      <Card>
        <CardHeader>
          <h2 className="text-sm font-semibold">Your screening interview</h2>
        </CardHeader>
        <CardBody>
          <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-2 text-sm">
            <dt className="text-fg-3">Employer</dt>
            <dd>{view.employer}</dd>
            {view.role ? (
              <>
                <dt className="text-fg-3">Role</dt>
                <dd>{view.role}</dd>
              </>
            ) : null}
            <dt className="text-fg-3">Reference</dt>
            <dd className="font-mono text-xs">{view.session_id}</dd>
          </dl>
        </CardBody>
      </Card>

      <Card>
        <CardHeader>
          <h2 className="text-sm font-semibold">What happens next</h2>
        </CardHeader>
        <CardBody>
          <ol className="list-decimal space-y-2 pl-5 text-sm leading-[1.55] text-fg-2">
            <li>Your interview was completed and submitted.</li>
            <li>
              Reviewers at {view.employer} read your answers alongside the
              transcript and make their own decision. Prepeet does not recommend
              anyone for hire or rejection.
            </li>
            <li>{view.employer} tells you the outcome directly.</li>
          </ol>
        </CardBody>
      </Card>

      {result.isPending ? (
        // Not a LoadingSurface: that is a second status region beside the
        // submission banner, and a screen reader would announce both.
        <div aria-busy="true">
          <SkeletonText width="75" />
        </div>
      ) : result.isError ? (
        <ErrorState
          what="What you may see of your result could not be loaded"
          safe="Your submission is unaffected: it is with the hiring team."
          reference={
            result.error instanceof ApiError && result.error.requestId
              ? result.error.requestId
              : "none"
          }
          action={
            <Button type="button" onClick={() => void result.refetch()}>
              Try again
            </Button>
          }
        />
      ) : (
        <Disclosed result={result.data} employer={view.employer} />
      )}

      <Card tone="subtle">
        <CardBody>
          <h2 className="text-sm font-semibold">Your data</h2>
          <p className="mt-2 text-sm leading-[1.6] text-fg-2">
            You can ask for a copy of everything held about you, including this
            interview, or for something to be corrected.
          </p>
          <div className="mt-3">
            <ButtonLink href="/privacy/requests" variant="secondary" size="sm">
              Request your data
            </ButtonLink>
          </div>
        </CardBody>
      </Card>

      <div className="flex flex-wrap gap-2">
        <ButtonLink href="/dashboard" variant="secondary">
          Go to your dashboard
        </ButtonLink>
      </div>
    </div>
  );
}

/** Each level's sentence for why the candidate sees what they see. */
const levelWords: Record<ScreeningResult["disclosure"], string> = {
  submission_only:
    "The rules that apply to this role allow this page to confirm your submission, and nothing more about it.",
  completion_status:
    "The rules that apply to this role allow this page to say how far your interview has got, but not what the evaluation found.",
  evidence_without_band:
    "The rules that apply to this role allow you to see the evidence taken from your own answers, without a rating.",
  full_evaluation:
    "The rules that apply to this role allow you to see the evidence taken from your own answers and the rating given to each competency.",
};

const statusWords: Record<ScreeningResult["status"], string> = {
  submitted: "Your interview has been submitted.",
  in_progress: "Your interview is still being processed.",
  completed: "Your interview is complete and waiting to be evaluated.",
  evaluated: "Your interview has been evaluated.",
};

function Disclosed({
  result,
  employer,
}: {
  result: ScreeningResult;
  employer: string;
}) {
  if (result.disclosure === "submission_only") {
    return (
      <Card tone="subtle">
        <CardBody>
          <h2 className="text-sm font-semibold">
            Why there is no result on this page
          </h2>
          <p className="mt-2 text-sm leading-[1.6] text-fg-2">
            {levelWords.submission_only}
          </p>
          <p className="mt-2 text-sm leading-[1.6] text-fg-2">
            The evaluation is written for the reviewers at {employer}, who make
            the decision themselves.
          </p>
        </CardBody>
      </Card>
    );
  }
  if (result.disclosure === "completion_status") {
    return (
      <Card tone="subtle">
        <CardBody>
          <p className="text-sm font-semibold">{statusWords[result.status]}</p>
          <p className="mt-2 text-sm leading-[1.6] text-fg-2">
            {levelWords.completion_status}
          </p>
        </CardBody>
      </Card>
    );
  }
  return <Evidence result={result} />;
}

function Evidence({ result }: { result: ScreeningResult }) {
  const showRating = result.disclosure === "full_evaluation";
  const quotes = result.evidence ?? [];
  return (
    <section aria-label="Your evidence">
      <Card>
        <CardHeader>
          <h2 className="text-sm font-semibold">Your evidence</h2>
        </CardHeader>
        <CardBody>
          <p className="text-sm leading-[1.6] text-fg-2">
            {levelWords[result.disclosure]}
          </p>
          {result.coverage ? (
            <p className="mt-3 text-sm font-semibold">
              Evidence was found for {result.coverage.covered} of{" "}
              {result.coverage.total} competencies.
            </p>
          ) : null}
          <ul className="mt-3 space-y-3">
            {(result.competencies ?? []).map((competency) => {
              const own = quotes.filter(
                (quote) => quote.competency_id === competency.competency_id,
              );
              return (
                <li
                  key={competency.competency_id}
                  className="rounded-md border border-border px-3 py-2"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-sm font-semibold">
                      {titleOf(competency.competency_id)}
                    </h3>
                    {showRating && competency.band ? (
                      <Badge tone="info">Band: {competency.band}</Badge>
                    ) : null}
                  </div>
                  <p className="mt-1 text-sm text-fg-2">
                    {competency.status === "assessed"
                      ? `${competency.evidence_count} ${competency.evidence_count === 1 ? "piece" : "pieces"} of evidence`
                      : "Not enough evidence in your answers to assess this"}
                  </p>
                  {own.length ? (
                    <ul className="mt-2 space-y-1">
                      {own.map((quote, index) => (
                        <li
                          key={index}
                          className="border-l-2 border-border pl-3 text-sm italic text-fg-2"
                        >
                          “{quote.quote}”
                        </li>
                      ))}
                    </ul>
                  ) : null}
                </li>
              );
            })}
          </ul>
        </CardBody>
      </Card>
    </section>
  );
}

/** A competency id made readable, as the practice results screen does. */
function titleOf(id: string): string {
  const words = id.replaceAll("-", " ").replaceAll("_", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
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
      what="Your receipt could not be loaded"
      safe="Your interview is unaffected; only this view failed."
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
