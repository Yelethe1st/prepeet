import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  LatencyMeter,
  latencyProbeEnabled,
  percentile,
  startLatencyProbe,
  webAudioLevel,
  type LatencyReport,
  type ProbeHandle,
  type ProbeRoom,
} from "./latency-probe";

/**
 * ICT-21's one shared measurement: the candidate's end of speech to the first
 * audible interviewer frame, read from the two tracks the browser actually
 * has. Taken the same way for both arms, so the composed loop and a native
 * engine are compared on the candidate's side of the wire rather than on
 * numbers each pipeline reports about itself.
 */

/** Feeds a run of samples at 10ms spacing; returns the next free instant. */
function feed(
  meter: LatencyMeter,
  from: number,
  until: number,
  mic: number,
  remote: number,
): number {
  let at = from;
  for (; at < until; at += 10) {
    meter.sample(at, mic, remote);
  }
  return at;
}

const LOUD = 0.2;
const QUIET = 0;

describe("the latency meter", () => {
  it("measures the end of the answer to the first interviewer frame", () => {
    const meter = new LatencyMeter();
    // The candidate answers for a second, then is silent until the reply.
    feed(meter, 0, 1000, LOUD, QUIET);
    feed(meter, 1000, 1700, QUIET, QUIET);
    feed(meter, 1700, 2500, QUIET, LOUD);

    const report = meter.report();
    // The last loud microphone sample is at 990, the reply begins at 1700.
    expect(report.latenciesMs).toEqual([710]);
    expect(report.responses).toBe(1);
    expect(report.talkOvers).toBe(0);
  });

  it("does not count the opening as a response, since it answers nobody", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 800, QUIET, LOUD);

    expect(meter.report().responses).toBe(0);
  });

  it("does not count the interviewer resuming after its own pause", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 500, LOUD, QUIET);
    feed(meter, 500, 900, QUIET, QUIET);
    feed(meter, 900, 1500, QUIET, LOUD);
    // A pause longer than the gap inside an utterance, then more speech with
    // nothing from the candidate in between: not a reply to anything.
    feed(meter, 1500, 2000, QUIET, QUIET);
    feed(meter, 2000, 2500, QUIET, LOUD);

    expect(meter.report().responses).toBe(1);
  });

  it("keeps one utterance whole across a gap between its words", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 500, LOUD, QUIET);
    feed(meter, 500, 900, QUIET, QUIET);
    feed(meter, 900, 1200, QUIET, LOUD);
    feed(meter, 1200, 1300, QUIET, QUIET);
    // The candidate's noise inside the interviewer's short gap is not an
    // answer, and the rest of the utterance is not a second reply.
    feed(meter, 1300, 1600, QUIET, LOUD);

    expect(meter.report().responses).toBe(1);
  });

  it("counts an interviewer who starts while the candidate is speaking as talk-over", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 1000, LOUD, QUIET);
    // Both loud: the reply began before the answer ended.
    feed(meter, 1000, 1400, LOUD, LOUD);

    const report = meter.report();
    expect(report.talkOvers).toBe(1);
    expect(report.responses).toBe(0);
  });

  it("does not hear the interviewer's own echo as the candidate", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 500, LOUD, QUIET);
    feed(meter, 500, 1100, QUIET, QUIET);
    // The microphone picks up the reply while it plays.
    feed(meter, 1100, 1800, LOUD, LOUD);
    feed(meter, 1800, 2300, QUIET, QUIET);
    feed(meter, 2300, 2800, QUIET, LOUD);

    // One reply, measured once; the echo did not open a second answer.
    expect(meter.report().latenciesMs).toEqual([610]);
  });

  it("ignores a single loud frame from the interviewer's side", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 500, LOUD, QUIET);
    meter.sample(700, QUIET, LOUD);
    feed(meter, 710, 1000, QUIET, QUIET);
    feed(meter, 1000, 1300, QUIET, LOUD);

    expect(meter.report().latenciesMs).toEqual([510]);
  });

  it("reports a median and p95 across replies", () => {
    const meter = new LatencyMeter();
    let at = 0;
    for (const silence of [400, 600, 800, 1000, 1200]) {
      at = feed(meter, at, at + 300, LOUD, QUIET);
      at = feed(meter, at, at + silence, QUIET, QUIET);
      at = feed(meter, at, at + 300, QUIET, LOUD);
      at = feed(meter, at, at + 400, QUIET, QUIET);
    }

    const report = meter.report();
    expect(report.responses).toBe(5);
    expect(report.p50Ms).toBe(810);
    expect(report.p95Ms).toBe(1210);
  });

  it("says whether the interviewer is speaking, for the scripted candidate", () => {
    const meter = new LatencyMeter();
    expect(meter.interviewerAudible()).toBe(false);
    feed(meter, 0, 300, QUIET, LOUD);
    expect(meter.interviewerAudible()).toBe(true);
    // A pause between words is still the same utterance.
    feed(meter, 300, 400, QUIET, QUIET);
    expect(meter.interviewerAudible()).toBe(true);
    feed(meter, 400, 700, QUIET, QUIET);
    expect(meter.interviewerAudible()).toBe(false);
  });

  it("holds counts and durations only, never anything that was said", () => {
    const meter = new LatencyMeter();
    feed(meter, 0, 300, LOUD, QUIET);
    feed(meter, 300, 600, QUIET, LOUD);

    const keys = Object.keys(meter.report()).sort();
    expect(keys).toEqual(
      [
        "latenciesMs",
        "p50Ms",
        "p95Ms",
        "responses",
        "sampleIntervalMs",
        "talkOvers",
      ].sort(),
    );
  });
});

describe("percentile", () => {
  it("is nearest-rank, so every value reported was measured", () => {
    expect(percentile([30, 10, 20], 50)).toBe(20);
    expect(percentile([1, 2, 3, 4, 5, 6, 7, 8, 9, 10], 95)).toBe(10);
  });

  it("is null with nothing measured, rather than zero", () => {
    expect(percentile([], 50)).toBeNull();
  });
});

describe("whether the probe runs", () => {
  it("runs only when the harness build switched it on", () => {
    expect(latencyProbeEnabled("true")).toBe(true);
    expect(latencyProbeEnabled(undefined)).toBe(false);
    expect(latencyProbeEnabled("false")).toBe(false);
    expect(latencyProbeEnabled("1")).toBe(false);
  });

  it("is off in an ordinary build", () => {
    expect(latencyProbeEnabled()).toBe(false);
  });
});

/** A track the probe can be handed; the level is set by the test. */
interface FakeLevel {
  level: number;
  closed: boolean;
}

function fakeRoom(): ProbeRoom & {
  emit(event: string, ...args: unknown[]): void;
  handlers: Map<string, ((...args: never[]) => void)[]>;
} {
  const handlers = new Map<string, ((...args: never[]) => void)[]>();
  return {
    handlers,
    localParticipant: { audioTrackPublications: new Map() },
    remoteParticipants: new Map(),
    on(event, handler) {
      handlers.set(event, [...(handlers.get(event) ?? []), handler]);
    },
    off(event, handler) {
      handlers.set(
        event,
        (handlers.get(event) ?? []).filter((h) => h !== handler),
      );
    },
    emit(event, ...args) {
      for (const handler of handlers.get(event) ?? []) {
        (handler as (...a: unknown[]) => void)(...args);
      }
    },
  };
}

function track(id: string): MediaStreamTrack {
  return { id, kind: "audio" } as MediaStreamTrack;
}

describe("the probe in a room", () => {
  let levels: Map<string, FakeLevel>;
  let published: ProbeHandle | undefined;
  let clock: number;

  const options = () => ({
    levelOf: (t: MediaStreamTrack) => {
      const level: FakeLevel = { level: 0, closed: false };
      levels.set(t.id, level);
      return {
        read: () => level.level,
        close: () => {
          level.closed = true;
        },
      };
    },
    now: () => clock,
    publish: (probe: ProbeHandle | undefined) => {
      published = probe;
    },
  });

  beforeEach(() => {
    vi.useFakeTimers();
    levels = new Map();
    published = undefined;
    clock = 0;
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  const tick = (ms: number): void => {
    for (let elapsed = 0; elapsed < ms; elapsed += 10) {
      clock += 10;
      vi.advanceTimersByTime(10);
    }
  };

  it("measures the microphone against the interviewer's track", () => {
    const room = fakeRoom();
    room.localParticipant.audioTrackPublications.set("mic", {
      track: { mediaStreamTrack: track("mic") },
    });
    room.remoteParticipants.set("interviewer", {
      identity: "interviewer",
      audioTrackPublications: new Map([
        ["voice", { track: { mediaStreamTrack: track("voice") } }],
      ]),
    });

    const stop = startLatencyProbe(room, "interviewer", options());
    levels.get("mic")!.level = LOUD;
    tick(500);
    levels.get("mic")!.level = QUIET;
    tick(600);
    levels.get("voice")!.level = LOUD;
    tick(300);

    // Last loud microphone sample at 500, first loud interviewer one at 1110.
    expect(published?.report().latenciesMs).toEqual([610]);
    expect(published?.interviewerAudible()).toBe(true);
    stop();
  });

  it("picks up tracks that arrive after it started", () => {
    const room = fakeRoom();
    const stop = startLatencyProbe(room, "interviewer", options());

    room.emit("localTrackPublished", {
      kind: "audio",
      track: { mediaStreamTrack: track("mic") },
    });
    // Somebody else's audio is not the interviewer's reply.
    room.emit(
      "trackSubscribed",
      { kind: "audio", mediaStreamTrack: track("other") },
      {},
      { identity: "observer" },
    );
    room.emit(
      "trackSubscribed",
      { kind: "audio", mediaStreamTrack: track("voice") },
      {},
      { identity: "interviewer" },
    );
    expect([...levels.keys()].sort()).toEqual(["mic", "voice"]);

    levels.get("mic")!.level = LOUD;
    tick(300);
    levels.get("mic")!.level = QUIET;
    tick(400);
    levels.get("voice")!.level = LOUD;
    tick(200);
    expect(published?.report().responses).toBe(1);
    stop();
  });

  it("ignores video and keeps measuring through a replaced track", () => {
    const room = fakeRoom();
    const stop = startLatencyProbe(room, "interviewer", options());

    room.emit("localTrackPublished", {
      kind: "video",
      track: { mediaStreamTrack: track("camera") },
    });
    room.emit("localTrackPublished", { kind: "audio" });
    room.emit("localTrackPublished", {
      kind: "audio",
      track: { mediaStreamTrack: track("mic-1") },
    });
    room.emit("localTrackPublished", {
      kind: "audio",
      track: { mediaStreamTrack: track("mic-2") },
    });

    expect(levels.has("camera")).toBe(false);
    // The first microphone's reader is released when it is replaced.
    expect(levels.get("mic-1")!.closed).toBe(true);
    stop();
  });

  it("samples nothing until both tracks are there", () => {
    const room = fakeRoom();
    const stop = startLatencyProbe(room, "interviewer", options());
    tick(200);

    expect(published?.report().responses).toBe(0);
    stop();
  });

  it("releases everything it opened when stopped", () => {
    const room = fakeRoom();
    room.localParticipant.audioTrackPublications.set("mic", {
      track: { mediaStreamTrack: track("mic") },
    });
    const stop = startLatencyProbe(room, "interviewer", options());
    room.emit(
      "trackSubscribed",
      { kind: "audio", mediaStreamTrack: track("voice") },
      {},
      { identity: "interviewer" },
    );

    stop();

    expect(levels.get("mic")!.closed).toBe(true);
    expect(levels.get("voice")!.closed).toBe(true);
    expect(published).toBeUndefined();
    expect(room.handlers.get("trackSubscribed")).toEqual([]);
    expect(room.handlers.get("localTrackPublished")).toEqual([]);
  });

  it("publishes where the harness reads it by default", () => {
    const room = fakeRoom();
    const stop = startLatencyProbe(room, "interviewer", {
      levelOf: options().levelOf,
    });
    const probe = (
      window as unknown as {
        __prepeetLatency?: { report(): LatencyReport };
      }
    ).__prepeetLatency;
    expect(probe?.report().responses).toBe(0);

    stop();
    expect(
      (window as unknown as { __prepeetLatency?: unknown }).__prepeetLatency,
    ).toBeUndefined();
  });
});

describe("reading a track's level", () => {
  it("is the RMS of the analyser's latest window", () => {
    const disconnected: string[] = [];
    const analyser = {
      fftSize: 0,
      getFloatTimeDomainData(into: Float32Array) {
        into.fill(0.5);
      },
      disconnect: () => disconnected.push("analyser"),
    };
    const source = {
      connect: vi.fn(),
      disconnect: () => disconnected.push("source"),
    };
    const context = {
      createMediaStreamSource: vi.fn(() => source),
      createAnalyser: () => analyser,
    };
    globalThis.MediaStream ??= class {
      constructor(readonly tracks: MediaStreamTrack[]) {}
    } as unknown as typeof MediaStream;

    const level = webAudioLevel(track("mic"), context);

    expect(source.connect).toHaveBeenCalledWith(analyser);
    expect(analyser.fftSize).toBe(512);
    expect(level.read()).toBeCloseTo(0.5);
    level.close();
    expect(disconnected).toEqual(["source", "analyser"]);
  });
});
