import { afterEach, describe, expect, it, vi } from "vitest";

import { ConnectionFailure, connectLive, type RoomLike } from "./connection";

/**
 * The connection wrapper's one law: the microphone is released every time,
 * on navigation, close and error alike. Each test constructs a way for
 * teardown to be forgotten and asserts it was not. The real Room comes from
 * livekit-client; these fakes implement the same structural surface, so the
 * wrapper's obligations are pinned independently of the SDK.
 */

class FakeRoom implements RoomLike {
  connected = false;
  micEnabled = false;
  disconnects = 0;
  handlers = new Map<string, Set<(...args: unknown[]) => void>>();
  audioStarted = 0;

  connectError: Error | null = null;
  micError: Error | null = null;

  async connect(): Promise<void> {
    if (this.connectError) {
      throw this.connectError;
    }
    this.connected = true;
  }

  async disconnect(): Promise<void> {
    this.connected = false;
    this.micEnabled = false;
    this.disconnects++;
    this.emit("disconnected");
  }

  localParticipant = {
    setMicrophoneEnabled: async (enabled: boolean) => {
      if (enabled && this.micError) {
        throw this.micError;
      }
      this.micEnabled = enabled;
      return undefined;
    },
  };

  async startAudio(): Promise<void> {
    this.audioStarted++;
  }

  on(event: string, handler: () => void): this {
    const set = this.handlers.get(event) ?? new Set();
    set.add(handler);
    this.handlers.set(event, set);
    return this;
  }

  off(event: string, handler: () => void): this {
    this.handlers.get(event)?.delete(handler);
    return this;
  }

  emit(event: string, ...args: unknown[]): void {
    for (const handler of this.handlers.get(event) ?? []) {
      handler(...args);
    }
  }
}

const grant = { url: "wss://rtc.test", token: "tok" };

afterEach(() => {
  vi.restoreAllMocks();
});

describe("connecting", () => {
  it("connects and opens the microphone", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });

    expect(room.connected).toBe(true);
    expect(room.micEnabled).toBe(true);
    await live.end();
  });

  it("an unreachable SFU is a named failure, and nothing is left holding media", async () => {
    const room = new FakeRoom();
    room.connectError = new Error("could not establish pc connection");

    await expect(
      connectLive(grant, { createRoom: () => room }),
    ).rejects.toSatisfy(
      (error: unknown) =>
        error instanceof ConnectionFailure && error.kind === "unreachable",
    );
    expect(room.micEnabled).toBe(false);
    expect(room.disconnects).toBeGreaterThan(0);
  });

  it("a refused microphone tears the connection down rather than sitting half-open", async () => {
    const room = new FakeRoom();
    room.micError = new Error("Permission denied");

    await expect(
      connectLive(grant, { createRoom: () => room }),
    ).rejects.toSatisfy(
      (error: unknown) =>
        error instanceof ConnectionFailure && error.kind === "microphone",
    );
    // The room was connected, then let go: a session nobody can speak into
    // must not keep a connection that looks alive.
    expect(room.connected).toBe(false);
  });

  it("a rejected token is named as authorization, not as a network mystery", async () => {
    const room = new FakeRoom();
    room.connectError = new Error("invalid token: expired");

    await expect(
      connectLive(grant, { createRoom: () => room }),
    ).rejects.toSatisfy(
      (error: unknown) =>
        error instanceof ConnectionFailure && error.kind === "unauthorized",
    );
  });
});

describe("teardown always releases the microphone", () => {
  it("on end, idempotently", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });

    await live.end();
    await live.end();

    expect(room.micEnabled).toBe(false);
    expect(room.disconnects).toBe(1);
  });

  it("on tab close: pagehide fires the same teardown", async () => {
    const room = new FakeRoom();
    await connectLive(grant, { createRoom: () => room });

    window.dispatchEvent(new Event("pagehide"));

    expect(room.micEnabled).toBe(false);
    expect(room.disconnects).toBe(1);
  });

  it("after end, the pagehide listener is gone, so nothing double-fires later", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });
    await live.end();

    window.dispatchEvent(new Event("pagehide"));

    expect(room.disconnects).toBe(1);
  });

  it("a server-side disconnect still runs local cleanup", async () => {
    const room = new FakeRoom();
    const ended = vi.fn();
    const live = await connectLive(grant, {
      createRoom: () => room,
      onEnded: ended,
    });

    room.emit("disconnected");

    expect(ended).toHaveBeenCalledTimes(1);
    // And ending again after the server already dropped us is quiet.
    await live.end();
  });

  it("an unexpected drop goes to recovery when the caller can recover", async () => {
    const room = new FakeRoom();
    const ended = vi.fn();
    const dropped = vi.fn();
    const live = await connectLive(grant, {
      createRoom: () => room,
      onEnded: ended,
      onDropped: dropped,
    });

    room.emit("disconnected");

    // RTC-03: the drop is a recovery trigger, not an ending.
    expect(dropped).toHaveBeenCalledTimes(1);
    expect(ended).not.toHaveBeenCalled();
    await live.end();
  });

  it("a deliberate end never lands in recovery", async () => {
    const room = new FakeRoom();
    const ended = vi.fn();
    const dropped = vi.fn();
    const live = await connectLive(grant, {
      createRoom: () => room,
      onEnded: ended,
      onDropped: dropped,
    });

    await live.end();

    expect(ended).toHaveBeenCalledTimes(1);
    expect(dropped).not.toHaveBeenCalled();
  });
});

/** A remote track with livekit-client's attach/detach surface. */
class FakeTrack {
  readonly kind: string;
  attached: HTMLMediaElement[] = [];
  detached = 0;

  constructor(kind: string) {
    this.kind = kind;
  }

  attach(): HTMLMediaElement {
    const element = document.createElement("audio");
    this.attached.push(element);
    return element;
  }

  detach(): HTMLMediaElement[] {
    this.detached++;
    const were = this.attached;
    this.attached = [];
    return were;
  }
}

describe("hearing the interviewer", () => {
  /**
   * The SFU delivering audio is not the candidate hearing it. livekit-client
   * never plays a remote track by itself: something has to attach it to a
   * media element. Nothing did, so Ama published audio into the room, the
   * browser received it, and the candidate sat in silence watching a caption
   * of words they could not hear.
   */
  it("plays a subscribed audio track", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });
    const track = new FakeTrack("audio");

    room.emit("trackSubscribed", track);

    expect(track.attached).toHaveLength(1);
    expect(document.body.contains(track.attached[0] ?? null)).toBe(true);
    await live.end();
  });

  it("lifts the browser's autoplay block rather than waiting to be asked", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });

    expect(room.audioStarted).toBeGreaterThan(0);
    await live.end();
  });

  it("leaves no audio element behind when the interview ends", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });
    const track = new FakeTrack("audio");
    room.emit("trackSubscribed", track);
    const element = track.attached[0];

    await live.end();

    expect(track.detached).toBe(1);
    expect(document.body.contains(element ?? null)).toBe(false);
  });

  it("ignores a video track, which this product never plays", async () => {
    const room = new FakeRoom();
    const live = await connectLive(grant, { createRoom: () => room });
    const track = new FakeTrack("video");

    room.emit("trackSubscribed", track);

    expect(track.attached).toHaveLength(0);
    await live.end();
  });
});
