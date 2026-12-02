"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { CalendarX2, CircleCheck, LogIn, SearchX } from "lucide-react";
import { useRef, useState, type FormEvent } from "react";

import { ApiError } from "@/lib/api/client";
import {
  Badge,
  Banner,
  Button,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
  Checkbox,
} from "@/shared/components";
import {
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
  SurfaceState,
} from "@/shared/states";

import { fetchDisclosure, startScreening, type Disclosure } from "./api";

/**
 * The screening consent screen (SCR-02).
 *
 * Built entirely from the campaign's pinned disclosure: the sections are the
 * employer's published text, and each consent is the employer's own
 * statement. This file writes headings and instructions, never a word the
 * candidate agrees to, because the record says they agreed to the document
 * with this digest and the record must be true. The version and digest sent
 * back are the ones read, and the server refuses any others.
 *
 * Required purposes gate the start here as well as on the server, so a
 * candidate is told before a round trip and focus lands on what is missing;
 * the server's gate is still the authority. Optional purposes left unticked
 * are sent as an explicit no, so the record holds a decision rather than a
 * silence somebody later has to interpret. Nothing is ever pre-ticked.
 */
export function ConsentScreen({ campaignId }: { campaignId: string }) {
  const disclosure = useQuery({
    queryKey: ["screening-disclosure", campaignId],
    queryFn: () => fetchDisclosure(campaignId),
    retry: false,
  });
  // A refusal that outlives the form it was given on: when the disclosure
  // changed under the candidate, the form is rebuilt for the new words and
  // this is what tells them why their answers are gone.
  const [notice, setNotice] = useState<string | null>(null);

  if (disclosure.isPending) {
    return (
      <LoadingSurface label="what you are agreeing to">
        <SkeletonText width="75" />
        <SkeletonBlock />
        <SkeletonBlock />
      </LoadingSurface>
    );
  }
  if (disclosure.isError) {
    return (
      <Unavailable
        error={disclosure.error}
        retry={() => void disclosure.refetch()}
      />
    );
  }

  return (
    <ConsentForm
      // Answers belong to the words they were given against. New words, new
      // form: nothing ticked for version 1.2.0 is carried to 1.3.0.
      key={`${disclosure.data.version}/${disclosure.data.digest}`}
      campaignId={campaignId}
      disclosure={disclosure.data}
      notice={notice}
      onStale={(message) => {
        setNotice(message);
        void disclosure.refetch();
      }}
    />
  );
}

/** Why the disclosure cannot be shown, each with its own way forward. */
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
        <p>
          Sign in with the address your invitation was sent to, then open the
          link in the invitation email again.
        </p>
      </SurfaceState>
    );
  }
  if (status === 404) {
    // The same answer whether the campaign exists or not, as the server gives.
    return (
      <SurfaceState
        role="status"
        icon={SearchX}
        heading="There is no invitation to this interview on this account"
      >
        <p>
          You may be signed in with a different address from the one invited.
          Open the link in the invitation email to accept it first.
        </p>
      </SurfaceState>
    );
  }
  if (status === 409) {
    return (
      <SurfaceState
        role="status"
        icon={CalendarX2}
        heading="This interview is not taking interviews now"
      >
        <p>
          The employer has closed it, so there is nothing to consent to and
          nothing was recorded. Contact them if you expected to take it.
        </p>
      </SurfaceState>
    );
  }
  return (
    <ErrorState
      what="What you are agreeing to could not be loaded"
      safe="Nothing has been recorded and no consent has been given."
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

/** Headings for the ten areas. Headings only: the text is the employer's. */
const areaHeadings: Record<Disclosure["sections"][number]["area"], string> = {
  employer: "Who is asking",
  purpose: "Why they are asking",
  ai_involvement: "How AI is involved",
  recording: "What is recorded",
  access: "Who sees it",
  retention: "How long it is kept",
  rights_route: "Your rights and how to use them",
  accommodations: "Adjustments you can ask for",
  result_disclosure: "What you will be told about the result",
  human_decision_ownership: "Who decides",
};

function ConsentForm({
  campaignId,
  disclosure,
  notice,
  onStale,
}: {
  campaignId: string;
  disclosure: Disclosure;
  notice: string | null;
  onStale: (message: string) => void;
}) {
  const [granted, setGranted] = useState<Record<string, boolean>>({});
  const [missing, setMissing] = useState(false);
  const boxes = useRef<Record<string, HTMLInputElement | null>>({});

  const start = useMutation({
    mutationFn: () =>
      startScreening({
        campaign_id: campaignId,
        disclosure_version: disclosure.version,
        disclosure_digest: disclosure.digest,
        consents: disclosure.purposes.map((purpose) => ({
          purpose: purpose.name,
          granted: granted[purpose.name] === true,
        })),
      }),
    onError: (error) => {
      if (error instanceof ApiError && error.fieldErrors.disclosure_digest) {
        onStale(error.fieldErrors.disclosure_digest);
      }
    },
  });

  if (start.isSuccess) {
    return (
      <SurfaceState
        role="status"
        icon={CircleCheck}
        heading="Your consent is recorded"
        actions={
          <ButtonLink
            href={`/screening/session/${start.data.session_id}/prepare`}
            variant="primary"
          >
            Prepare for the interview
          </ButtonLink>
        }
      >
        <p>
          {disclosure.employer}&apos;s interview is being prepared. Nothing has
          been recorded yet: the interview does not begin until you start it.
        </p>
        <p className="mt-2 font-mono text-xs text-fg-3">
          Reference {start.data.session_id}
        </p>
      </SurfaceState>
    );
  }

  const required = disclosure.purposes.filter((purpose) => purpose.required);
  const given = required.filter((purpose) => granted[purpose.name]).length;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    const firstMissing = required.find((purpose) => !granted[purpose.name]);
    if (firstMissing) {
      setMissing(true);
      boxes.current[firstMissing.name]?.focus();
      return;
    }
    setMissing(false);
    start.mutate();
  };

  const serverRefusal =
    start.error instanceof ApiError
      ? (start.error.fieldErrors.consents ??
        (start.error.fieldErrors.disclosure_digest
          ? null
          : start.error.message))
      : start.error?.message;

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <Badge tone="primary">Screening</Badge>
        <Badge tone="outline">Disclosure version {disclosure.version}</Badge>
      </div>
      <h1 className="font-display text-2xl tracking-[-0.02em]">
        What {disclosure.employer} is asking you to agree to
      </h1>
      {disclosure.role ? (
        <p className="mt-1.5 text-sm text-fg-2">{disclosure.role}</p>
      ) : null}

      <div className="mt-5 space-y-4">
        {notice && !start.isPending && !missing && !start.isError ? (
          <Banner tone="danger">{notice}</Banner>
        ) : null}

        <Card tone="accent">
          <CardHeader>
            <h2 className="text-sm font-semibold">
              Read this before you consent
            </h2>
          </CardHeader>
          <CardBody>
            <div className="space-y-4">
              {disclosure.sections.map((section) => (
                <section key={section.area}>
                  <h3 className="text-sm font-semibold">
                    {areaHeadings[section.area]}
                  </h3>
                  <p className="mt-1 text-sm leading-[1.6] whitespace-pre-line text-fg-2">
                    {section.text}
                  </p>
                </section>
              ))}
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardHeader>
            <h2 className="text-sm font-semibold">Your consent</h2>
          </CardHeader>
          <CardBody>
            <form noValidate onSubmit={submit}>
              <div className="space-y-3">
                {disclosure.purposes.map((purpose) => (
                  <label
                    key={purpose.name}
                    className="flex cursor-pointer items-start gap-3"
                  >
                    <Checkbox
                      ref={(box) => {
                        boxes.current[purpose.name] = box;
                      }}
                      checked={granted[purpose.name] === true}
                      aria-invalid={
                        missing && purpose.required && !granted[purpose.name]
                      }
                      onChange={(event) => {
                        const checked = event.target.checked;
                        setGranted((current) => ({
                          ...current,
                          [purpose.name]: checked,
                        }));
                      }}
                    />
                    <span className="text-sm">
                      {purpose.statement}{" "}
                      {purpose.required ? (
                        <span className="font-semibold text-danger">
                          Required
                        </span>
                      ) : (
                        <span className="text-fg-3">Optional</span>
                      )}
                    </span>
                  </label>
                ))}
              </div>

              {missing && given < required.length ? (
                <p
                  role="alert"
                  className="mt-3 text-sm font-semibold text-danger"
                >
                  The interview cannot go ahead without the consents marked
                  required. Optional ones you can leave unticked.
                </p>
              ) : null}
              {!missing && serverRefusal ? (
                <p
                  role="alert"
                  className="mt-3 text-sm font-semibold text-danger"
                >
                  {serverRefusal}
                </p>
              ) : null}

              <div className="mt-5 flex flex-wrap items-center gap-3">
                <Button type="submit" size="lg" disabled={start.isPending}>
                  Give consent and continue
                </Button>
                <p className="text-sm text-fg-3" aria-live="polite">
                  {given} of {required.length} required{" "}
                  {required.length === 1 ? "consent" : "consents"} given.
                  Refusing an optional one never affects your interview.
                </p>
              </div>
            </form>
          </CardBody>
        </Card>
      </div>
    </div>
  );
}
