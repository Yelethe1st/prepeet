"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { LogIn } from "lucide-react";
import Link from "next/link";
import { useId, useRef, useState, type FormEvent } from "react";

import { ApiError } from "@/lib/api/client";
import {
  Badge,
  Banner,
  Button,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
  type BadgeTone,
} from "@/shared/components";
import {
  ErrorState,
  LoadingSurface,
  SkeletonBlock,
  SkeletonText,
  SurfaceState,
} from "@/shared/states";

import {
  downloadDataExport,
  fileDataRequest,
  listDataRequests,
  type DataRequest,
  type DataRequestKind,
} from "./api";

/**
 * SEC-07's surface: a person's requests about their own data.
 *
 * Asking and seeing where each request stands are one page, because the
 * question somebody arrives with is usually both: "can I get my data, and
 * where is the copy I asked for?". Every request says who owns it and when
 * it is due, which is fixed when it is received, and the privacy team's
 * progress is shown in their own words, including what could not be done and
 * why. An answered request shows the evidence the person can keep.
 *
 * Practice and screening alike: a person who only ever screened for an
 * employer has the same rights, so the page sits outside the practice shell
 * and the receipt links here.
 */

const kinds: { kind: DataRequestKind; label: string; hint: string }[] = [
  {
    kind: "export",
    label: "A copy of your data",
    hint: "Everything Prepeet holds about you: your profile, documents, sessions, transcripts, evaluations and consents.",
  },
  {
    kind: "correction",
    label: "Correct something",
    hint: "Tell us what is wrong and it will be put right wherever it was used.",
  },
  {
    kind: "deletion",
    label: "Delete your data",
    hint: "Everything you have practised goes, including your progress history and goals.",
  },
];

const kindLabel: Record<DataRequestKind, string> = Object.fromEntries(
  kinds.map((entry) => [entry.kind, entry.label]),
) as Record<DataRequestKind, string>;

const stateWords: Record<
  DataRequest["state"],
  { label: string; tone: BadgeTone }
> = {
  received: { label: "Received", tone: "neutral" },
  in_progress: { label: "In progress", tone: "info" },
  completed: { label: "Done", tone: "success" },
  partly_completed: { label: "Partly done", tone: "warning" },
  refused: { label: "Refused", tone: "danger" },
};

const day = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "long",
  year: "numeric",
});

export function DataRequestsScreen() {
  const requests = useQuery({
    queryKey: ["data-requests"],
    queryFn: listDataRequests,
    retry: false,
  });

  if (requests.isPending) {
    return (
      <LoadingSurface label="your data requests">
        <SkeletonText width="50" />
        <SkeletonBlock />
      </LoadingSurface>
    );
  }
  if (requests.isError) {
    const status =
      requests.error instanceof ApiError ? requests.error.status : 0;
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
            Your data requests are yours alone, so they are shown only once you
            sign in.
          </p>
        </SurfaceState>
      );
    }
    return (
      <ErrorState
        what="Your data requests could not be loaded"
        safe="Any request you already made is unaffected and still being worked on."
        reference={
          requests.error instanceof ApiError && requests.error.requestId
            ? requests.error.requestId
            : "none"
        }
        action={
          <Button type="button" onClick={() => void requests.refetch()}>
            Try again
          </Button>
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      <h1 className="font-display text-2xl tracking-[-0.02em]">Your data</h1>
      <p className="text-sm leading-[1.6] text-fg-2">
        Ask for a copy of what Prepeet holds about you, for something to be
        corrected, or for it to be deleted. Each request is answered by the date
        shown, and you can see how it is going here.
      </p>
      <RequestForm />
      <section aria-labelledby="requests-heading" className="space-y-3">
        <h2 id="requests-heading" className="text-base font-semibold">
          Your requests
        </h2>
        {requests.data.length === 0 ? (
          <p className="text-sm text-fg-2">You have not made any requests.</p>
        ) : (
          requests.data.map((request) => (
            <RequestCard key={request.id} request={request} />
          ))
        )}
      </section>
    </div>
  );
}

function RequestForm() {
  const client = useQueryClient();
  const [kind, setKind] = useState<DataRequestKind | null>(null);
  const [detail, setDetail] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const detailBox = useRef<HTMLTextAreaElement>(null);
  const firstChoice = useRef<HTMLInputElement>(null);
  const detailId = useId();

  const file = useMutation({
    // Wrapped: the query library passes a context as a second argument, and
    // the call should send exactly the request and nothing beside it.
    mutationFn: (request: Parameters<typeof fileDataRequest>[0]) =>
      fileDataRequest(request),
    onSuccess: () => {
      setKind(null);
      setDetail("");
      void client.invalidateQueries({ queryKey: ["data-requests"] });
    },
  });

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (kind === null) {
      setProblem("Choose what you are asking for.");
      firstChoice.current?.focus();
      return;
    }
    if (kind === "correction" && detail.trim() === "") {
      setProblem("Say what is wrong, so it can be put right.");
      detailBox.current?.focus();
      return;
    }
    setProblem(null);
    file.mutate(
      kind === "correction" ? { kind, detail: detail.trim() } : { kind },
    );
  };

  const refusal =
    file.error instanceof ApiError
      ? (Object.values(file.error.fieldErrors)[0] ?? file.error.message)
      : file.error?.message;

  return (
    <Card>
      <CardHeader>
        <h2 className="text-sm font-semibold">Make a request</h2>
      </CardHeader>
      <CardBody>
        <form noValidate onSubmit={submit}>
          <fieldset>
            <legend className="sr-only">What you are asking for</legend>
            <div className="space-y-3">
              {kinds.map((entry, index) => (
                <label
                  key={entry.kind}
                  className="flex cursor-pointer items-start gap-2.5 text-sm"
                >
                  <input
                    ref={index === 0 ? firstChoice : undefined}
                    type="radio"
                    name="kind"
                    value={entry.kind}
                    checked={kind === entry.kind}
                    onChange={() => {
                      setKind(entry.kind);
                      setProblem(null);
                    }}
                    className="mt-0.5 h-[18px] w-[18px] flex-none accent-primary"
                  />
                  <span>
                    <span className="block font-semibold">{entry.label}</span>
                    <span className="block text-fg-2">{entry.hint}</span>
                  </span>
                </label>
              ))}
            </div>
          </fieldset>

          {kind === "correction" ? (
            <div className="mt-4 space-y-1">
              <label htmlFor={detailId} className="text-sm font-semibold">
                What is wrong
              </label>
              <textarea
                id={detailId}
                ref={detailBox}
                className="w-full rounded-md border border-border-strong bg-surface p-3 text-sm"
                rows={3}
                maxLength={2000}
                value={detail}
                onChange={(event) => setDetail(event.target.value)}
              />
            </div>
          ) : null}

          {kind === "deletion" ? (
            <div className="mt-4 space-y-2 text-sm leading-[1.55] text-fg-2">
              <p>
                Some records may have to be kept for a time, such as an
                interview an employer must hold as a hiring record. If so, you
                will be told what was kept, why, and until when.
              </p>
              <p>
                Only want to remove one session and keep your progress?{" "}
                <Link className="text-primary underline" href="/practice">
                  Delete it from your sessions
                </Link>{" "}
                instead.
              </p>
            </div>
          ) : null}

          {problem ? (
            <p role="alert" className="mt-3 text-sm font-semibold text-danger">
              {problem}
            </p>
          ) : file.isError ? (
            <p role="alert" className="mt-3 text-sm font-semibold text-danger">
              {refusal}
            </p>
          ) : null}
          {file.isSuccess ? (
            <div className="mt-3">
              <Banner tone="success">
                {file.data.export
                  ? "Your copy is ready. Download it from your requests below."
                  : `Request received. It is due by ${day.format(new Date(file.data.due_at))}.`}
              </Banner>
            </div>
          ) : null}

          <div className="mt-4">
            <Button type="submit" busy={file.isPending}>
              Send request
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

function RequestCard({ request }: { request: DataRequest }) {
  const headingId = useId();
  const state = stateWords[request.state];
  return (
    <article aria-labelledby={headingId}>
      <Card>
        <CardBody>
          <div className="flex flex-wrap items-center gap-2">
            <h3 id={headingId} className="text-sm font-semibold">
              {kindLabel[request.kind]}
            </h3>
            <Badge tone={state.tone}>{state.label}</Badge>
          </div>
          <dl className="mt-3 grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1 text-sm">
            <dt className="text-fg-3">Asked</dt>
            <dd>{day.format(new Date(request.received_at))}</dd>
            <dt className="text-fg-3">Due by</dt>
            <dd>{day.format(new Date(request.due_at))}</dd>
            <dt className="text-fg-3">Answered by</dt>
            <dd>{request.owner}</dd>
            {request.detail ? (
              <>
                <dt className="text-fg-3">What you said</dt>
                <dd>{request.detail}</dd>
              </>
            ) : null}
          </dl>
          {request.export ? (
            <ExportCopy requestId={request.id} copy={request.export} />
          ) : null}
          {request.events.length ? (
            <ol className="mt-3 space-y-2 border-l-2 border-border pl-3">
              {request.events.map((event, index) => (
                <li key={index} className="text-sm">
                  <span className="text-fg-3">
                    {day.format(new Date(event.recorded_at))}
                  </span>{" "}
                  <span className="font-semibold">
                    {stateWords[event.state].label}.
                  </span>{" "}
                  <span className="text-fg-2">{event.note}</span>
                  {event.evidence ? (
                    <span className="mt-1 block rounded-md bg-surface-2 px-2 py-1">
                      Keep this:{" "}
                      <span className="font-mono text-xs">
                        {event.evidence}
                      </span>
                    </span>
                  ) : null}
                </li>
              ))}
            </ol>
          ) : null}
        </CardBody>
      </Card>
    </article>
  );
}

/**
 * The copy an export request produced: saved as a file through the person's
 * own session, named with the date it was made, with the digest shown so
 * they can tell later exactly which copy they hold. Once it expires it says
 * so, and how to get a fresh one, rather than offering a button that fails.
 */
function ExportCopy({
  requestId,
  copy,
}: {
  requestId: string;
  copy: NonNullable<DataRequest["export"]>;
}) {
  const download = useMutation({
    mutationFn: () => downloadDataExport(requestId),
    onSuccess: (exported) => {
      const file = new Blob([exported.content], { type: "application/json" });
      const url = URL.createObjectURL(file);
      const link = document.createElement("a");
      link.href = url;
      link.download = `prepeet-data-${exported.created_at.slice(0, 10)}.json`;
      link.click();
      URL.revokeObjectURL(url);
    },
  });
  const expired = copy.purged || new Date(copy.expires_at) <= new Date();

  return (
    <div className="mt-3 rounded-md bg-surface-2 px-3 py-2 text-sm">
      {expired ? (
        <p className="text-fg-2">
          This copy expired on {day.format(new Date(copy.expires_at))} and has
          been removed. Make a new request for a fresh one.
        </p>
      ) : (
        <>
          <p className="text-fg-2">
            Your copy is ready. It is available until{" "}
            {day.format(new Date(copy.expires_at))}, and only to you, signed in.
          </p>
          <div className="mt-2">
            <Button
              type="button"
              size="sm"
              busy={download.isPending}
              onClick={() => download.mutate()}
            >
              Download your copy
            </Button>
          </div>
        </>
      )}
      <p className="mt-2 text-fg-3">
        Keep this to identify the copy:{" "}
        <span className="font-mono text-xs break-all">{copy.digest}</span>
      </p>
      {download.isError ? (
        <p role="alert" className="mt-2 font-semibold text-danger">
          {download.error instanceof ApiError
            ? download.error.message
            : "The download did not work. Nothing changed; try again."}
        </p>
      ) : null}
    </div>
  );
}
