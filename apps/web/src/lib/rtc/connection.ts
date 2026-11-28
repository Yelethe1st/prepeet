import { Room } from "livekit-client";

/**
 * The browser's side of ADR-0012's topology: connect to the SFU with the
 * grant SES-02 minted, open the microphone, and guarantee the release.
 *
 * The one law here is the ticket's second box: teardown always releases the
 * microphone, on navigation, close and error alike. Every path out of a
 * connection - explicit end, component unmount, tab close, connect failure,
 * microphone refusal, the server dropping us - funnels into a single
 * idempotent teardown, because two cleanup paths is one that will be
 * forgotten.
 */

/** The structural surface the wrapper needs; livekit-client's Room has it. */
export interface RoomLike {
  connect(url: string, token: string): Promise<void>;
  disconnect(): Promise<void>;
  localParticipant: {
    setMicrophoneEnabled(enabled: boolean): Promise<unknown>;
    /**
     * The room's data channel, for the controls the agent has to hear at
     * once: an explicit "done answering" cannot wait for the timeline to
     * be polled. Optional because a room stub in a test has none.
     */
    publishData?(
      data: Uint8Array,
      options?: { reliable?: boolean; topic?: string },
    ): Promise<void>;
  };
  on(event: string, handler: (...args: never[]) => void): unknown;
  off(event: string, handler: (...args: never[]) => void): unknown;
  /**
   * Lifts the browser's autoplay block. Optional because a room stub in a
   * test has none, and because a browser that never blocked needs nothing.
   */
  startAudio?(): Promise<void>;
}

/**
 * The part of livekit-client's Track this module touches: attach builds a
 * media element wired to the track, detach takes every one of them back.
 */
interface RemoteTrackLike {
  kind: string;
  attach(): HTMLMediaElement;
  detach(): HTMLMediaElement[];
}

/**
 * Why a connection could not be had, as a name the screen can offer
 * recovery for. A spinner is not an answer; the third box forbids it.
 */
export type FailureKind = "unauthorized" | "microphone" | "unreachable";

export class ConnectionFailure extends Error {
  readonly kind: FailureKind;

  constructor(kind: FailureKind, cause: unknown) {
    super(`live connection failed: ${kind}`);
    this.name = "ConnectionFailure";
    this.kind = kind;
    this.cause = cause;
  }
}

export interface LiveConnection {
  room: RoomLike;
  /** Idempotent teardown: disconnects and releases the microphone. */
  end(): Promise<void>;
}

export interface ConnectOptions {
  /** Swappable for tests; defaults to livekit-client's Room. */
  createRoom?: () => RoomLike;
  /** Called once when the connection is over, whoever ended it. */
  onEnded?: () => void;
  /**
   * Called instead of onEnded when the server drops the connection and the
   * caller can recover: RTC-03's chain resumes into a fresh connection, so
   * an unexpected drop is a recovery trigger rather than an ending. A
   * deliberate end never lands here.
   */
  onDropped?: () => void;
}

export async function connectLive(
  grant: { url: string; token: string },
  options: ConnectOptions = {},
): Promise<LiveConnection> {
  const room = options.createRoom?.() ?? (new Room() as unknown as RoomLike);

  // Every element this connection put in the document, so teardown can take
  // them all back. An interview that ended leaving an audio element attached
  // to a dead track is the tab that keeps its recording indicator lit.
  const playing = new Set<RemoteTrackLike>();
  const stopPlaying = (): void => {
    for (const track of playing) {
      for (const element of track.detach()) {
        element.remove();
      }
    }
    playing.clear();
  };

  /**
   * Play a remote audio track.
   *
   * livekit-client delivers a subscribed track but never plays it: attaching
   * it to a media element is the caller's job. Without this the interviewer
   * published audio, the browser received it, and the candidate sat in
   * silence reading a caption of words nobody spoke aloud to them.
   */
  const onTrackSubscribed = (track: RemoteTrackLike): void => {
    if (!track || track.kind !== "audio") {
      return;
    }
    const element = track.attach();
    element.autoplay = true;
    // Audible but not visible: the page draws its own speaking state, and a
    // default control strip under the transcript is not that design.
    element.hidden = true;
    document.body.append(element);
    playing.add(track);
  };

  let ended = false;
  const end = async (): Promise<void> => {
    if (ended) {
      return;
    }
    ended = true;
    window.removeEventListener("pagehide", onPageHide);
    room.off("disconnected", onServerDisconnect);
    room.off("trackSubscribed", onTrackSubscribed as (...a: never[]) => void);
    stopPlaying();
    try {
      // disconnect stops and releases every local track; the microphone
      // indicator goes off with it.
      await room.disconnect();
    } finally {
      options.onEnded?.();
    }
  };

  // The tab closing mid-answer is the case people forget: pagehide is the
  // event that still fires then, and the browser gives it enough time to
  // let the tracks go.
  const onPageHide = (): void => {
    void end();
  };
  const onServerDisconnect = (): void => {
    if (!ended) {
      ended = true;
      window.removeEventListener("pagehide", onPageHide);
      room.off("disconnected", onServerDisconnect);
      room.off("trackSubscribed", onTrackSubscribed as (...a: never[]) => void);
      stopPlaying();
      if (options.onDropped) {
        options.onDropped();
      } else {
        options.onEnded?.();
      }
    }
  };

  try {
    await room.connect(grant.url, grant.token);
  } catch (cause) {
    await room.disconnect().catch(() => undefined);
    throw new ConnectionFailure(classify(cause), cause);
  }

  try {
    await room.localParticipant.setMicrophoneEnabled(true);
  } catch (cause) {
    // A connection nobody can speak into must not sit there looking alive.
    await room.disconnect().catch(() => undefined);
    throw new ConnectionFailure("microphone", cause);
  }

  window.addEventListener("pagehide", onPageHide);
  room.on("disconnected", onServerDisconnect);
  // Subscribed before any track arrives: the interviewer is dispatched when
  // this grant creates the room, so its audio can land while we are still
  // setting up, and a listener attached afterwards would miss the first
  // question entirely.
  room.on("trackSubscribed", onTrackSubscribed as (...a: never[]) => void);
  // Autoplay is blocked until a gesture in most browsers. Pressing start was
  // that gesture, so this resolves; if it does not, the candidate hears
  // nothing and no error explains it, which is why the failure is logged
  // rather than swallowed.
  await room.startAudio?.().catch((cause: unknown) => {
    console.error("the browser refused to start audio", cause);
  });

  return { room, end };
}

function classify(cause: unknown): FailureKind {
  const text = cause instanceof Error ? cause.message.toLowerCase() : "";
  if (
    text.includes("token") ||
    text.includes("unauthorized") ||
    text.includes("permission")
  ) {
    return "unauthorized";
  }
  return "unreachable";
}
