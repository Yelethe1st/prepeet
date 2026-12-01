"use client";

import { useQuery } from "@tanstack/react-query";
import { CircleDashed, ShieldCheck } from "lucide-react";

import { listGoals } from "@/lib/api/goals";
import { listSessions, type InterviewSession } from "@/lib/api/sessions";
import {
  Badge,
  ButtonLink,
  Card,
  CardBody,
  CardHeader,
  Icon,
  PageHeader,
  SectionHead,
  TextLink,
} from "@/shared/components";
import { EmptyState, SkeletonBlock } from "@/shared/states";

import { getReadiness, type RoleReadiness } from "./api";
import { RecommendedNext } from "./RecommendedNext";

/**
 * The candidate's home: candidate-dashboard.html.
 *
 * # The recorded deviation, and it is the headline of the screen
 *
 * The prototype's dashboard is built around a dial: a 72 in a ring, labelled
 * "Ready-ish", with a confidence bracket under every competency bar. None of
 * that is portable and the reason is not effort.
 *
 * No endpoint returns a readiness figure. `/me/progression/readiness` answers
 * bands per competency against a pinned standard, and the schema's own comment
 * says a list is returned rather than reduced because a backend engineer's
 * readiness and a nurse's are not comparable quantities. ADR-0015 is the other
 * half: a number beside a person will be read as a probability that hiring them
 * succeeds, whatever the tooltip says, and statistical-looking intervals are
 * forbidden until QUA-03 calibrates them. Computing a 72 here from the bands
 * would invent exactly the figure both documents exist to prevent, on the
 * screen a candidate looks at most often.
 *
 * So the dial is bands, and the bracket is the evidence standing the server
 * already serves. A competency nobody has asked about is in its own list, below
 * the ones with a reading, saying it has not been asked. That rule is the one
 * the whole progression context turns on and this is the screen where it is
 * easiest to lose: an unasked question rendered beside a badly answered one
 * reads as a failure nobody ever had.
 *
 * # Four reads, and one of them failing is not the page failing
 *
 * Readiness, sessions and goals are separate queries. A person whose goals will
 * not load can still see their sessions, and the part that is missing says so.
 * A dashboard that goes blank because one of four endpoints is slow is a
 * dashboard that is down far more often than the product is.
 */
export function DashboardScreen({ greetingName }: { greetingName: string }) {
  const readiness = useQuery({
    queryKey: ["readiness"],
    queryFn: getReadiness,
  });
  const sessions = useQuery({ queryKey: ["sessions"], queryFn: listSessions });
  const goals = useQuery({ queryKey: ["goals"], queryFn: listGoals });

  const roles = readiness.data?.roles ?? [];
  const recent = (sessions.data ?? []).slice(0, 4);
  const activeGoals = (goals.data ?? []).filter(
    (progress) => progress.goal.status === "active",
  );

  // Nothing anywhere, and every read has answered. A page of empty cards is
  // worse than one sentence and the thing that fills them.
  const nothingYet =
    readiness.isSuccess &&
    sessions.isSuccess &&
    goals.isSuccess &&
    roles.length === 0 &&
    recent.length === 0 &&
    activeGoals.length === 0;

  return (
    <>
      <PageHeader
        eyebrow={today()}
        title={`Good to see you, ${greetingName}`}
        description={
          nothingYet
            ? "Nothing has been measured yet. One session is enough to start."
            : "Where your practice stands, and the sessions it came from."
        }
        actions={
          <>
            <ButtonLink variant="secondary" href="/practice">
              All sessions
            </ButtonLink>
            <ButtonLink href="/practice/new">Start an interview</ButtonLink>
          </>
        }
      />

      {nothingYet ? (
        <EmptyState
          title="Your practice starts with one session"
          icon={CircleDashed}
          action={
            <ButtonLink href="/practice/new">
              Start a practice interview
            </ButtonLink>
          }
        >
          <p>
            Once you have practised, this page shows what each competency
            currently reaches, how current that reading is, and the sessions
            behind it.
          </p>
        </EmptyState>
      ) : (
        <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_340px]">
          <div className="min-w-0">
            {readiness.isError ? (
              <Card tone="subtle">
                <CardBody>
                  <p className="text-sm text-fg-2" role="status">
                    Your standing could not be loaded. Nothing is lost: every
                    reading is stored and the rest of this page is current.
                  </p>
                </CardBody>
              </Card>
            ) : readiness.isPending ? (
              <SkeletonBlock />
            ) : (
              roles.map((role) => <RoleCard key={role.role} role={role} />)
            )}

            {/*
              Its own query, as every part of this page is: a suggestion that
              will not load must not take the standing above it with it.
            */}
            <RecommendedNext />

            {recent.length > 0 && (
              <section aria-labelledby="recent-heading" className="mt-8">
                <SectionHead
                  id="recent-heading"
                  title="Recent sessions"
                  action={<TextLink href="/practice">All sessions</TextLink>}
                />
                <Card>
                  <ul data-testid="recent-sessions">
                    {recent.map((session, index) => (
                      <li
                        key={session.id}
                        className={
                          index === 0 ? "" : "border-t border-border-subtle"
                        }
                      >
                        <SessionRow session={session} />
                      </li>
                    ))}
                  </ul>
                </Card>
              </section>
            )}
          </div>

          <aside className="flex min-w-0 flex-col gap-4">
            {activeGoals.length > 0 && (
              <Card>
                <CardHeader>
                  <h2>What you are working on</h2>
                </CardHeader>
                <CardBody>
                  <ul className="flex flex-col gap-3">
                    {activeGoals.slice(0, 3).map((progress) => (
                      <li
                        key={progress.goal.id}
                        className="flex items-start justify-between gap-3 text-sm"
                      >
                        <span className="min-w-0">
                          {progress.goal.subject_id}
                        </span>
                        <Badge
                          tone={
                            progress.state === "reached" ? "success" : "neutral"
                          }
                        >
                          {goalWord(progress.state)}
                        </Badge>
                      </li>
                    ))}
                  </ul>
                  <p className="mt-4">
                    <TextLink href="/goals">All goals</TextLink>
                  </p>
                </CardBody>
              </Card>
            )}

            {/*
              The prototype's privacy card, and it earns its place on the one
              screen that gathers everything a person has been measured on.
              ADR-0018 makes the isolation guarantee required candidate-facing
              copy wherever practice and screening meet, and this is where they
              meet most often: this page is the reason somebody would wonder.
            */}
            <Card tone="subtle">
              <CardBody>
                <h2 className="flex items-center gap-2 text-sm font-semibold">
                  <Icon glyph={ShieldCheck} size="sm" tone="text-primary" />
                  Your practice stays yours
                </h2>
                <p className="mt-2 text-sm leading-[1.55] text-fg-2">
                  Recordings, transcripts and bands from practice are visible
                  only to you and are never shared with employers. A screening
                  interview is a separate thing and is always labelled as one.
                </p>
              </CardBody>
            </Card>
          </aside>
        </div>
      )}
    </>
  );
}

/** One role, against the standard that judged it. */
function RoleCard({ role }: { role: RoleReadiness }) {
  return (
    <Card>
      <CardHeader>
        <div className="min-w-0">
          <h2>{role.role}</h2>
          {/*
            A readiness that cannot say what judged it cannot be audited or
            reproduced, which is why the endpoint returns the reference, the
            version and a digest, and why the screen prints the first two.
          */}
          <p
            className="mt-1 text-xs text-fg-3"
            data-testid={`standard-${role.role}`}
          >
            <span className="font-mono">{role.standard_reference}</span>,
            version {role.standard_version}
          </p>
        </div>
      </CardHeader>

      <CardBody>
        <ul
          className="flex flex-col gap-2"
          data-testid={`readiness-${role.role}`}
        >
          {role.assessed.map((competency) => (
            <li
              key={competency.competency_id}
              className="flex flex-wrap items-center justify-between gap-2 text-sm"
              data-testid={`competency-${competency.competency_id}`}
            >
              <span className="min-w-0 font-medium">{competency.name}</span>
              <span className="flex items-center gap-2">
                <span className="text-xs text-fg-3">
                  {standingWord(competency.standing)}
                </span>
                <Badge tone="primary">{competency.band}</Badge>
              </span>
            </li>
          ))}
        </ul>

        {/*
          Below the ones with a reading, and visibly not among them. Never a
          band, never a bar, never a position in an ordering that implies one:
          a competency nobody has been asked about is not one somebody answered
          badly, and this screen is where that difference is most easily lost.
        */}
        {role.unassessed.length > 0 && (
          <div className="mt-5 border-t border-border-subtle pt-4">
            <h3 className="text-xs font-semibold text-fg-3">
              Not asked yet, so not scored
            </h3>
            <ul className="mt-2 flex flex-col gap-1.5">
              {role.unassessed.map((competency) => (
                <li
                  key={competency.competency_id}
                  className="text-sm text-fg-2"
                  data-testid={`unassessed-${competency.competency_id}`}
                >
                  {competency.name}
                  <span className="sr-only">
                    . No session has covered this yet.
                  </span>
                </li>
              ))}
            </ul>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

/** One row in the recent list: what it was, and the way back into it. */
function SessionRow({ session }: { session: InterviewSession }) {
  return (
    <a
      href={`/session/${session.id}/results`}
      className="flex flex-wrap items-center justify-between gap-3 px-5 py-4 no-underline hover:bg-surface-2"
    >
      <span className="min-w-0">
        <span className="block text-sm font-semibold text-fg">
          {session.config.shape}
        </span>
        <span className="block text-xs text-fg-3">
          {session.config.role} · {session.config.persona} ·{" "}
          {session.config.minutes} min
        </span>
      </span>
      <span className="text-xs text-fg-3">{when(session.created_at)}</span>
    </a>
  );
}

/** The eyebrow's date, in the reader's own locale rather than ours. */
function today(): string {
  return new Date().toLocaleDateString(undefined, {
    weekday: "long",
    day: "numeric",
    month: "long",
  });
}

function when(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, {
    day: "numeric",
    month: "short",
    year: "numeric",
  });
}

/**
 * How current a reading is, in words. "Solid" from six months ago and "solid"
 * from last week are different claims, and the server serves the difference
 * rather than leaving the browser to work it out.
 */
function standingWord(standing: string): string {
  if (standing === "fresh") return "Measured recently";
  if (standing === "aging") return "Ageing";
  if (standing === "stale") return "Stale";
  return "Not yet measured";
}

/** A goal's state as a word, never as a zero. */
function goalWord(state: string): string {
  if (state === "reached") return "Reached";
  if (state === "in_progress") return "In progress";
  if (state === "incomparable") return "Not comparable";
  return "Not started";
}
