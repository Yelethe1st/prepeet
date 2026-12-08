import { describe, expect, it } from "vitest";

import {
  chooseSelection,
  converse,
  harnessResult,
  type CandidateDriver,
  type Catalogue,
} from "./latency-harness";

import type { LatencyReport } from "./latency-probe";

/**
 * The real-stack harness's decisions, tested without a browser: which
 * interview it sits, when its scripted candidate answers, and what it writes
 * down. The Playwright glue in e2e-latency/ only connects these to a page.
 */

const catalogue: Catalogue = {
  roles: [
    { id: "backend", discipline: "eng", shapes: ["behavioural", "system"] },
    { id: "frontend", discipline: "eng", shapes: ["behavioural"] },
  ],
  shapes: [
    { id: "system", minutes: [45, 30] },
    { id: "behavioural", minutes: [30, 15, 20] },
  ],
  personas: [
    { id: "architect", shapes: ["system"] },
    { id: "coach", shapes: [] },
  ],
};

describe("choosing the interview", () => {
  it("takes the first role, its first shape, a persona that runs it, and the shortest length", () => {
    expect(chooseSelection(catalogue, {})).toEqual({
      discipline: "eng",
      role: "backend",
      shape: "behavioural",
      persona: "coach",
      minutes: 15,
    });
  });

  it("sits exactly what it was told to, so both arms sit the same interview", () => {
    expect(
      chooseSelection(catalogue, {
        role: "backend",
        shape: "system",
        persona: "architect",
        minutes: "45",
      }),
    ).toEqual({
      discipline: "eng",
      role: "backend",
      shape: "system",
      persona: "architect",
      minutes: 45,
    });
  });

  it("refuses a choice the catalogue does not offer, by name", () => {
    expect(() => chooseSelection(catalogue, { role: "chef" })).toThrow(
      /role "chef"/,
    );
    expect(() =>
      chooseSelection(catalogue, { role: "frontend", shape: "system" }),
    ).toThrow(/shape "system"/);
    expect(() =>
      chooseSelection(catalogue, { shape: "system", persona: "nobody" }),
    ).toThrow(/persona "nobody"/);
    expect(() => chooseSelection(catalogue, { minutes: "17" })).toThrow(
      /17 minutes/,
    );
  });

  it("refuses an empty catalogue rather than inventing an interview", () => {
    expect(() =>
      chooseSelection({ roles: [], shapes: [], personas: [] }, {}),
    ).toThrow(/no role/);
    expect(() =>
      chooseSelection(
        { ...catalogue, personas: [{ id: "architect", shapes: ["system"] }] },
        { shape: "behavioural" },
      ),
    ).toThrow(/no persona/);
    expect(() =>
      chooseSelection({ ...catalogue, shapes: [] }, { role: "frontend" }),
    ).toThrow(/shape "behavioural"/);
    expect(() =>
      chooseSelection(
        {
          ...catalogue,
          roles: [{ id: "idle", discipline: "eng", shapes: [] }],
        },
        {},
      ),
    ).toThrow(/for role "idle"/);
    expect(() =>
      chooseSelection(
        { ...catalogue, shapes: [{ id: "behavioural", minutes: [] }] },
        {},
      ),
    ).toThrow(/no length/);
  });
});

/**
 * A pretend room on a pretend clock. The interviewer's speech is a list of
 * spans; the candidate's answers are recorded with the instant they began.
 */
function fakeRoom(options: {
  speech: (answered: number) => [number, number][];
  clipMs?: number;
  endsAt?: number;
}): CandidateDriver & { said: { clip: number; at: number }[] } {
  let clock = 0;
  const said: { clip: number; at: number }[] = [];
  const spans = (): [number, number][] => options.speech(said.length);
  return {
    said,
    now: () => clock,
    sleep: (ms) => {
      clock += ms;
      return Promise.resolve();
    },
    interviewerAudible: () =>
      Promise.resolve(
        spans().some(([from, to]) => clock >= from && clock < to),
      ),
    ended: () =>
      Promise.resolve(options.endsAt !== undefined && clock >= options.endsAt),
    say: (clip) => {
      said.push({ clip, at: clock });
      clock += options.clipMs ?? 1000;
      return Promise.resolve();
    },
  };
}

const policy = {
  settleMs: 1500,
  openingSettleMs: 8000,
  replyTimeoutMs: 10_000,
  pollMs: 100,
};

describe("the scripted candidate", () => {
  it("answers each question only after the interviewer has finished it", async () => {
    // The opening runs 0-3s; each answer is followed by a 2s question
    // starting 800ms after the answer ends.
    const room = fakeRoom({
      speech: (answered) => {
        const spans: [number, number][] = [[0, 3000]];
        for (let index = 0; index < answered; index += 1) {
          const answerEnd = room.said[index]!.at + 1000;
          spans.push([answerEnd + 800, answerEnd + 2800]);
        }
        return spans;
      },
    });

    const outcome = await converse(room, 3, policy);

    expect(outcome).toEqual({ answered: 3, unanswered: 0, endedBy: "turns" });
    // The first answer waits for the opening plus the opening's settle window.
    expect(room.said[0]!.at).toBeGreaterThanOrEqual(3000 + 8000);
    for (let index = 1; index < room.said.length; index += 1) {
      const previousEnd = room.said[index - 1]!.at + 1000;
      expect(room.said[index]!.at).toBeGreaterThanOrEqual(
        previousEnd + 2800 + 1500,
      );
    }
    expect(room.said.map((each) => each.clip)).toEqual([0, 1, 2]);
  });

  it("waits out the pause between the disclosure and the greeting", async () => {
    // As measured on the first live run: the pinned disclosure, five seconds
    // while the model writes the greeting, then the greeting. The agent does
    // not listen until the greeting ends, so an answer in that pause is lost.
    const room = fakeRoom({
      speech: () => [
        [200, 7900],
        [13_000, 23_600],
      ],
    });

    await converse(room, 1, policy);

    expect(room.said[0]!.at).toBeGreaterThanOrEqual(23_600 + 8000);
  });

  it("does not answer into a pause in the middle of a question", async () => {
    // One question with a 1s pause inside it, shorter than the settle window.
    const room = fakeRoom({
      speech: () => [
        [0, 2000],
        [3000, 5000],
      ],
    });

    await converse(room, 1, policy);

    expect(room.said[0]!.at).toBeGreaterThanOrEqual(5000 + 1500);
  });

  it("counts a question that never came, and stops after two in a row", async () => {
    const room = fakeRoom({ speech: () => [[0, 1000]] });

    const outcome = await converse(room, 5, policy);

    expect(outcome).toEqual({
      answered: 0,
      unanswered: 2,
      endedBy: "silence",
    });
    expect(room.said).toHaveLength(2);
  });

  it("stops when the interview ends, whoever ended it", async () => {
    // Ends just after the first answer: opening to 1s, settled by 9s,
    // the answer runs to 10s.
    const room = fakeRoom({ speech: () => [[0, 1000]], endsAt: 10_500 });

    const outcome = await converse(room, 5, policy);

    expect(outcome.endedBy).toBe("ended");
    expect(room.said).toHaveLength(1);
  });

  it("stops before the opening if the interview ends first", async () => {
    const room = fakeRoom({ speech: () => [], endsAt: 0 });

    expect(await converse(room, 5, policy)).toEqual({
      answered: 0,
      unanswered: 0,
      endedBy: "ended",
    });
  });

  it("counts an interviewer who never opened as silence, saying nothing", async () => {
    const room = fakeRoom({ speech: () => [] });

    const outcome = await converse(room, 5, policy);

    expect(outcome.endedBy).toBe("silence");
    expect(room.said).toHaveLength(0);
  });
});

const report: LatencyReport = {
  responses: 2,
  latenciesMs: [700, 900],
  p50Ms: 700,
  p95Ms: 900,
  talkOvers: 0,
  sampleIntervalMs: 10,
};

describe("the result the harness writes", () => {
  const result = harnessResult({
    sessionId: "ses-1",
    label: "pilot",
    startedAt: "2026-12-07T09:00:00.000Z",
    selection: {
      discipline: "eng",
      role: "backend",
      shape: "behavioural",
      persona: "coach",
      minutes: 15,
    },
    conversation: { answered: 2, unanswered: 0, endedBy: "turns" },
    report,
  });

  it("names the session so its arm is joined from the study's own record", () => {
    expect(result.session_id).toBe("ses-1");
    expect(result.schema).toBe("prepeet.latency-harness/1");
    expect(result.latency).toEqual(report);
  });

  it("writes a missing label as null, not as a word", () => {
    const unlabelled = harnessResult({
      sessionId: "ses-2",
      startedAt: "2026-12-07T09:00:00.000Z",
      selection: result.selection,
      conversation: { answered: 0, unanswered: 0, endedBy: "silence" },
      report,
    });
    expect(unlabelled.label).toBeNull();
  });

  it("holds counts, durations and identifiers only, never anything said", () => {
    // Every string in the document, wherever it sits. None may be speech:
    // the clips' words and the interviewer's never reach it.
    const strings: string[] = [];
    const walk = (value: unknown): void => {
      if (typeof value === "string") {
        strings.push(value);
      } else if (value && typeof value === "object") {
        Object.values(value).forEach(walk);
      }
    };
    walk(result);

    expect(strings.sort()).toEqual(
      [
        "prepeet.latency-harness/1",
        "ses-1",
        "pilot",
        "2026-12-07T09:00:00.000Z",
        "eng",
        "backend",
        "behavioural",
        "coach",
        "turns",
      ].sort(),
    );
  });
});
