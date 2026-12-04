import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { observeHealth, type HealthRoom, type LiveHealth } from "./health";

/**
 * RTC-07's first box from the room's side: notice, before the candidate is
 * left talking to nothing, that the interviewer has gone or that their own
 * connection has turned bad. The readings are plain facts the screen can
 * name; what to do about them is the screen's.
 */

type Handler = (...args: never[]) => void;

function fakeRoom(present: string[] = []) {
  const handlers = new Map<string, Set<Handler>>();
  const room: HealthRoom = {
    localParticipant: { identity: "user-1" },
    remoteParticipants: new Map(
      present.map((identity) => [identity, { identity }]),
    ),
    on(event, handler) {
      if (!handlers.has(event)) {
        handlers.set(event, new Set());
      }
      handlers.get(event)?.add(handler);
      return room;
    },
    off(event, handler) {
      handlers.get(event)?.delete(handler);
      return room;
    },
  };
  const emit = (event: string, ...args: unknown[]) => {
    for (const handler of handlers.get(event) ?? []) {
      (handler as (...a: unknown[]) => void)(...args);
    }
  };
  return {
    room,
    handlers,
    join(identity: string) {
      room.remoteParticipants.set(identity, { identity });
      emit("participantConnected", { identity });
    },
    leave(identity: string) {
      room.remoteParticipants.delete(identity);
      emit("participantDisconnected", { identity });
    },
    quality(identity: string, quality: string) {
      emit("connectionQualityChanged", quality, { identity });
    },
  };
}

function watch(
  room: HealthRoom,
  absentAfterMs = 20_000,
): { readings: LiveHealth[]; stop: () => void } {
  const readings: LiveHealth[] = [];
  const stop = observeHealth(room, "interviewer", {
    absentAfterMs,
    onChange: (health) => readings.push(health),
  });
  return { readings, stop };
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("the interviewer's presence", () => {
  it("says nothing while the interviewer is in the room", () => {
    const { room } = fakeRoom(["interviewer"]);
    const { readings } = watch(room);

    vi.advanceTimersByTime(60_000);

    expect(readings).toEqual([]);
  });

  it("waits out a blip before calling the interviewer gone", () => {
    // ADR-0012's first tier: under roughly twenty seconds is
    // indistinguishable from thinking, and an alarm would be noise.
    const fake = fakeRoom(["interviewer"]);
    const { readings } = watch(fake.room);

    fake.leave("interviewer");
    vi.advanceTimersByTime(19_000);
    expect(readings).toEqual([]);
    fake.join("interviewer");
    vi.advanceTimersByTime(60_000);

    expect(readings).toEqual([]);
  });

  it("calls the interviewer gone once the blip window passes, and back when they return", () => {
    const fake = fakeRoom(["interviewer"]);
    const { readings } = watch(fake.room);

    fake.leave("interviewer");
    vi.advanceTimersByTime(20_000);
    expect(readings.at(-1)).toEqual({
      interviewerAbsent: true,
      unstable: false,
    });

    fake.join("interviewer");
    expect(readings.at(-1)).toEqual({
      interviewerAbsent: false,
      unstable: false,
    });
  });

  it("gives an interviewer who has not joined yet the same window", () => {
    const fake = fakeRoom();
    const { readings } = watch(fake.room);

    vi.advanceTimersByTime(19_999);
    expect(readings).toEqual([]);
    vi.advanceTimersByTime(1);

    expect(readings).toEqual([{ interviewerAbsent: true, unstable: false }]);
  });

  it("does not restart the window when a leave is reported twice", () => {
    // A second report must not push the warning further away; the
    // candidate has been talking to nothing since the first.
    const fake = fakeRoom(["interviewer"]);
    const { readings } = watch(fake.room);

    fake.leave("interviewer");
    vi.advanceTimersByTime(15_000);
    fake.leave("interviewer");
    vi.advanceTimersByTime(5_000);

    expect(readings).toEqual([{ interviewerAbsent: true, unstable: false }]);
  });

  it("ignores anybody else coming and going", () => {
    const fake = fakeRoom(["interviewer"]);
    const { readings } = watch(fake.room);

    fake.join("egress-recorder");
    fake.leave("egress-recorder");
    vi.advanceTimersByTime(60_000);

    expect(readings).toEqual([]);
  });
});

describe("the candidate's own connection", () => {
  it("calls a poor or lost connection unstable, at once, and clears it when it recovers", () => {
    const fake = fakeRoom(["interviewer"]);
    const { readings } = watch(fake.room);

    fake.quality("user-1", "poor");
    expect(readings.at(-1)).toEqual({
      interviewerAbsent: false,
      unstable: true,
    });
    fake.quality("user-1", "lost");
    // The same reading again is not news.
    expect(readings).toHaveLength(1);

    fake.quality("user-1", "good");
    expect(readings.at(-1)).toEqual({
      interviewerAbsent: false,
      unstable: false,
    });
  });

  it("does not read the interviewer's connection as the candidate's", () => {
    const fake = fakeRoom(["interviewer"]);
    const { readings } = watch(fake.room);

    fake.quality("interviewer", "poor");

    expect(readings).toEqual([]);
  });
});

describe("stopping", () => {
  it("unsubscribes and cancels a pending absence", () => {
    const fake = fakeRoom(["interviewer"]);
    const { readings, stop } = watch(fake.room);

    fake.leave("interviewer");
    stop();
    vi.advanceTimersByTime(60_000);

    expect(readings).toEqual([]);
    for (const set of fake.handlers.values()) {
      expect(set.size).toBe(0);
    }
  });
});
