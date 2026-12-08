/**
 * The decisions of ICT-21's real-stack latency harness, kept apart from the
 * browser so each one is tested (RTC-01's first box, run for the engine
 * comparison).
 *
 * The harness in e2e-latency/ signs a prepared person in, creates a practice
 * session, and plays a scripted candidate into the live room through a
 * synthetic microphone, while the probe in latency-probe.ts measures each
 * reply as the candidate hears it. What lives here is what it decides:
 * which interview it sits, when the scripted candidate answers, and what it
 * writes down. Nothing here is imported by the application.
 */

import type { LatencyReport } from "./latency-probe";

/** The catalogue fields the choice reads; the API's objects carry more. */
export interface Catalogue {
  roles: { id: string; discipline: string; shapes: string[] }[];
  shapes: { id: string; minutes: number[] }[];
  /** A persona with no shapes runs any of them, as the contract says. */
  personas: { id: string; shapes: string[] }[];
}

/** What the harness was told to sit, from its environment. */
export interface Choice {
  role?: string;
  shape?: string;
  persona?: string;
  minutes?: string;
}

/** A complete, catalogue-valid practice interview. */
export interface Selection {
  discipline: string;
  role: string;
  shape: string;
  persona: string;
  minutes: number;
}

/**
 * The interview to sit: whatever was chosen, checked against the catalogue,
 * and the first valid option for anything left open.
 *
 * Checked here rather than left to the server's refusal because a comparison
 * whose two arms sat different interviews is worthless, and a run that
 * silently sat a default after a typo would be exactly that. The default
 * length is the shortest, since a harness run spends real vendor minutes.
 */
export function chooseSelection(
  catalogue: Catalogue,
  choice: Choice,
): Selection {
  const role = choice.role
    ? catalogue.roles.find((each) => each.id === choice.role)
    : catalogue.roles[0];
  if (!role) {
    throw new Error(
      choice.role
        ? `role "${choice.role}" is not in the catalogue`
        : "the catalogue has no role to sit",
    );
  }

  const shapeId = choice.shape ?? role.shapes[0];
  if (!shapeId || !role.shapes.includes(shapeId)) {
    throw new Error(
      `shape "${choice.shape ?? ""}" is not offered for role "${role.id}"`,
    );
  }
  const shape = catalogue.shapes.find((each) => each.id === shapeId);
  if (!shape) {
    throw new Error(`shape "${shapeId}" is not in the catalogue`);
  }

  const runs = (persona: { shapes: string[] }): boolean =>
    persona.shapes.length === 0 || persona.shapes.includes(shape.id);
  let persona: { id: string } | undefined;
  if (choice.persona) {
    persona = catalogue.personas.find(
      (each) => each.id === choice.persona && runs(each),
    );
    if (!persona) {
      throw new Error(
        `persona "${choice.persona}" is not in the catalogue for shape "${shape.id}"`,
      );
    }
  } else {
    persona = catalogue.personas.find(runs);
    if (!persona) {
      throw new Error(`no persona runs shape "${shape.id}"`);
    }
  }

  if (shape.minutes.length === 0) {
    throw new Error(`shape "${shape.id}" has no length to run at`);
  }
  const minutes = choice.minutes
    ? Number(choice.minutes)
    : Math.min(...shape.minutes);
  if (!shape.minutes.includes(minutes)) {
    throw new Error(
      `${choice.minutes} minutes is not a length shape "${shape.id}" runs`,
    );
  }

  return {
    discipline: role.discipline,
    role: role.id,
    shape: shape.id,
    persona: persona.id,
    minutes,
  };
}

/** The page, as the scripted candidate sees it. */
export interface CandidateDriver {
  /** The probe's view: is the interviewer speaking now. */
  interviewerAudible(): Promise<boolean>;
  /** Plays one answer clip into the microphone; resolves when it has played. */
  say(clip: number): Promise<void>;
  /** Whether the interview has ended, whoever ended it. */
  ended(): Promise<boolean>;
  now(): number;
  sleep(ms: number): Promise<void>;
}

export interface TurnPolicy {
  /**
   * Quiet after interviewer speech before the candidate answers. Longer than
   * a pause between an interviewer's sentences, so the candidate does not
   * answer half a question; the probe measures from the end of the answer,
   * so this wait is not part of any latency.
   */
  settleMs: number;
  /**
   * The same, for the opening, which is two utterances: the pinned
   * disclosure, then the model's greeting once it is written. The first live
   * run measured five seconds between them, and the agent does not listen
   * until the greeting ends, so an answer given in that pause is never heard
   * and every later turn runs one step out of phase. Longer than the model's
   * slowest greeting, at the cost of a few idle seconds once per session.
   */
  openingSettleMs: number;
  /**
   * How long to wait for the interviewer before counting no reply. Long,
   * because a candidate who gives up and speaks again lands an answer in a
   * turn still being decided: the second live run did that at 30 seconds,
   * against a reasoning model that took 43, and both that turn's numbers
   * measured the harness instead of the interviewer.
   */
  replyTimeoutMs: number;
  pollMs: number;
}

export const DEFAULT_POLICY: TurnPolicy = {
  settleMs: 2000,
  openingSettleMs: 12_000,
  replyTimeoutMs: 120_000,
  pollMs: 100,
};

/** How a scripted conversation went, as counts. */
export interface Conversation {
  /** Answers the interviewer replied to. */
  answered: number;
  /** Answers it did not reply to within the timeout. */
  unanswered: number;
  /**
   * `turns` when every clip was played, `ended` when the interview ended,
   * `silence` when the interviewer stopped replying.
   */
  endedBy: "turns" | "ended" | "silence";
}

/**
 * Two missed replies in a row means the interviewer is not listening, and
 * more clips would only spend vendor minutes saying so.
 */
const SILENCES_BEFORE_STOPPING = 2;

type TurnOutcome = "finished" | "silent" | "ended";

// Waits for the interviewer to speak and then fall quiet for the settle
// window. Quiet before it has spoken is waiting, not a finished turn.
async function waitForInterviewer(
  driver: CandidateDriver,
  policy: TurnPolicy,
  settleMs: number,
): Promise<TurnOutcome> {
  const started = driver.now();
  let heard = false;
  let quietSince: number | undefined;
  for (;;) {
    if (await driver.ended()) {
      return "ended";
    }
    const now = driver.now();
    if (await driver.interviewerAudible()) {
      heard = true;
      quietSince = undefined;
    } else if (heard) {
      quietSince ??= now;
      if (now - quietSince >= settleMs) {
        return "finished";
      }
    } else if (now - started >= policy.replyTimeoutMs) {
      return "silent";
    }
    await driver.sleep(policy.pollMs);
  }
}

/**
 * The scripted candidate: hears the opening, then answers with each clip in
 * turn, each only after the interviewer has finished speaking.
 *
 * Driven by the interviewer's audio rather than a clock, because a fixed
 * schedule talks over a long question, and talk-over is one of the things
 * being counted.
 */
export async function converse(
  driver: CandidateDriver,
  clips: number,
  policy: TurnPolicy = DEFAULT_POLICY,
): Promise<Conversation> {
  const opening = await waitForInterviewer(
    driver,
    policy,
    policy.openingSettleMs,
  );
  if (opening !== "finished") {
    return {
      answered: 0,
      unanswered: 0,
      endedBy: opening === "ended" ? "ended" : "silence",
    };
  }

  let answered = 0;
  let unanswered = 0;
  let silentRun = 0;
  for (let clip = 0; clip < clips; clip += 1) {
    await driver.say(clip);
    const reply = await waitForInterviewer(driver, policy, policy.settleMs);
    if (reply === "ended") {
      return { answered, unanswered, endedBy: "ended" };
    }
    if (reply === "finished") {
      answered += 1;
      silentRun = 0;
      continue;
    }
    unanswered += 1;
    silentRun += 1;
    if (silentRun >= SILENCES_BEFORE_STOPPING) {
      return { answered, unanswered, endedBy: "silence" };
    }
  }
  return { answered, unanswered, endedBy: "turns" };
}

/** One run's document, as written to disk. */
export interface HarnessResult {
  schema: "prepeet.latency-harness/1";
  /**
   * The session's arm is not here: the server assigns it, and the study's
   * own record of it is the authority. The findings join on this id.
   */
  session_id: string;
  label: string | null;
  started_at: string;
  selection: Selection;
  turns: { answered: number; unanswered: number; ended_by: string };
  latency: LatencyReport;
}

/**
 * The document one run writes. Counts, durations and identifiers only: the
 * clips' words and the interviewer's never reach it, which the tests prove.
 */
export function harnessResult(input: {
  sessionId: string;
  label?: string;
  startedAt: string;
  selection: Selection;
  conversation: Conversation;
  report: LatencyReport;
}): HarnessResult {
  return {
    schema: "prepeet.latency-harness/1",
    session_id: input.sessionId,
    label: input.label ?? null,
    started_at: input.startedAt,
    selection: input.selection,
    turns: {
      answered: input.conversation.answered,
      unanswered: input.conversation.unanswered,
      ended_by: input.conversation.endedBy,
    },
    latency: input.report,
  };
}
