"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { Button } from "@/shared/components";
import { ConnectionFailure, type LiveConnection } from "@/lib/rtc/connection";
import { type LiveHealth } from "@/lib/rtc/health";
import { Recovery, type RecoveryPhase } from "@/lib/rtc/recovery";
import {
  observeSpeakers,
  type Speaker,
  type SpeakerRoom,
} from "@/lib/rtc/speakers";
import { type Claim } from "@/lib/rtc/tab-lock";
import { Timeline } from "@/lib/rtc/timeline";

import { InterviewSurface } from "./InterviewSurface";
import { ReconnectionOverlay } from "./ReconnectionOverlay";
import {
  completeInterview,
  completeScreening,
  getInterview,
  getScreeningLive,
  replayEvents,
  replayScreeningEvents,
  resumeInterview,
  resumeScreening,
  sendEvents,
  sendScreeningEvents,
  type Replay,
  type SurfaceSession,
} from "./api";
import type { AckView, WireEvent } from "@/lib/rtc/timeline";
import { PhaseNotice, startLiveConnection } from "./LiveScreenParts";

/** What the live room reads of a session, whichever mode it is. */
export interface LiveSession extends SurfaceSession {
  state: string;
  cursor?: { connection_epoch: number; accepted_sequence: number };
}

/**
 * The routes one mode's live room speaks to. Practice and screening run the
 * same protocol on separate routes (IAM-06), so the room is written once and
 * told which routes are its own; neither can reach the other's sessions.
 */
export interface LiveApi {
  read: (sessionId: string) => Promise<LiveSession>;
  resume: (sessionId: string) => Promise<{
    realtime: { url: string; token: string };
    /** The epoch the new connection speaks, when the answer says. */
    epoch?: number;
    acceptedSequence: number;
    /** The session, when the answer carries it; otherwise it is read. */
    session?: LiveSession;
  }>;
  send: (
    sessionId: string,
    epoch: number,
    events: WireEvent[],
  ) => Promise<AckView>;
  replay: Replay;
  complete: (
    sessionId: string,
    epoch: number,
    finalSequence: number,
  ) => Promise<unknown>;
  /** Where the candidate lands once the interview is over. */
  completeHref: (sessionId: string) => string;
  /** Where the candidate goes back to when joining fails. */
  prepareHref: (sessionId: string) => string;
}

// Each entry calls through at call time, so the imported function is the
// one in force when it runs.
export const practiceLive: LiveApi = {
  read: (sessionId) => getInterview(sessionId),
  resume: async (sessionId) => {
    const resumed = await resumeInterview(sessionId);
    return {
      realtime: resumed.realtime,
      epoch: resumed.session.cursor?.connection_epoch,
      acceptedSequence: resumed.recovery.accepted_sequence,
      session: resumed.session,
    };
  },
  send: (sessionId, epoch, events) => sendEvents(sessionId, epoch, events),
  replay: (sessionId, afterEpoch, afterSequence) =>
    replayEvents(sessionId, afterEpoch, afterSequence),
  complete: (sessionId, epoch, finalSequence) =>
    completeInterview(sessionId, epoch, finalSequence),
  completeHref: (sessionId) => `/session/${sessionId}/complete`,
  prepareHref: (sessionId) => `/session/${sessionId}/prepare`,
};

export const screeningLive: LiveApi = {
  read: async (sessionId) => {
    const view = await getScreeningLive(sessionId);
    return { mode: "screening", state: view.state, cursor: view.cursor };
  },
  resume: async (sessionId) => {
    const resumed = await resumeScreening(sessionId);
    return {
      realtime: resumed.realtime,
      epoch: resumed.connection_epoch,
      acceptedSequence: resumed.recovery.accepted_sequence,
    };
  },
  send: (sessionId, epoch, events) =>
    sendScreeningEvents(sessionId, epoch, events),
  replay: (sessionId, afterEpoch, afterSequence) =>
    replayScreeningEvents(sessionId, afterEpoch, afterSequence),
  complete: (sessionId, epoch, finalSequence) =>
    completeScreening(sessionId, epoch, finalSequence),
  completeHref: (sessionId) => `/screening/session/${sessionId}/complete`,
  prepareHref: (sessionId) => `/screening/session/${sessionId}/prepare`,
};

/**
 * The live route's connection shell - RTC-01's joining and RTC-03's
 * recovery. One tab holds the session; joining opens the control timeline
 * and tells the server the connection established; an unexpected drop runs
 * the recovery chain under the ported overlay; and a refresh or an expired
 * grant resumes into the same session rather than bouncing to prepare,
 * because the session is the server's and losing a tab loses nothing.
 *
 * Every way this can end is a named explanation with a way forward. The
 * ticket's old law still holds: never a spinner with no words.
 */

export type Phase =
  | { kind: "connecting" }
  | { kind: "live" }
  | { kind: "occupied" }
  | { kind: "no-grant" }
  | { kind: "failed"; failure: ConnectionFailure["kind"] }
  | { kind: "ended" }
  | { kind: "expired" }
  | { kind: "superseded" }
  | { kind: "unresumable" };

export function LiveScreen({
  sessionId,
  routes = practiceLive,
}: {
  sessionId: string;
  /** The mode's routes; practice's unless the page says otherwise. */
  routes?: LiveApi;
}) {
  const router = useRouter();
  const [phase, setPhase] = useState<Phase>({ kind: "connecting" });
  const [recovering, setRecovering] = useState<Extract<
    RecoveryPhase,
    { kind: "reconnecting" | "exhausted" }
  > | null>(null);
  const [recovered, setRecovered] = useState(false);

  const [session, setSession] = useState<LiveSession | null>(null);
  const connection = useRef<LiveConnection | null>(null);
  const timeline = useRef<Timeline | null>(null);
  const recovery = useRef<Recovery | null>(null);
  const claim = useRef<Claim | null>(null);
  // RTC-07: whether anybody is listening. Watched per connection, so a
  // recovery's fresh room gets a fresh watcher and a fresh reading.
  const [health, setHealth] = useState<LiveHealth | undefined>(undefined);
  const stopHealth = useRef<(() => void) | null>(null);
  const stopWatching = useCallback((): void => {
    stopHealth.current?.();
    stopHealth.current = null;
  }, []);

  // What the surface needs from the room: the microphone, and who the SFU
  // hears. Both indirect through the ref so a recovery's fresh connection
  // is picked up without re-rendering the surface.
  const micControl = useMemo(
    () => ({
      setMicrophoneEnabled: async (enabled: boolean): Promise<void> => {
        await connection.current?.room.localParticipant?.setMicrophoneEnabled(
          enabled,
        );
      },
    }),
    [],
  );
  // The candidate ending their own answer, by releasing the talk key or by
  // saying they are done. Each goes two ways: into the timeline, so the
  // record and the server's own assembly see it and it survives a
  // reconnection the way a segment does; and onto the room's data channel,
  // because the agent assembles turns live and cannot wait for the timeline
  // to tell it the candidate has finished.
  const endAnswer = useCallback(
    (kind: "done_answering" | "push_to_talk_released"): void => {
      timeline.current?.record(`candidate.${kind}`);
      void connection.current?.room.localParticipant
        ?.publishData?.(
          new TextEncoder().encode(JSON.stringify({ type: kind })),
          {
            reliable: true,
            topic: "controller",
          },
        )
        ?.catch(() => undefined);
    },
    [],
  );
  const subscribeSpeakers = useCallback(
    (onChange: (speaker: Speaker) => void): (() => void) => {
      const room = connection.current?.room;
      if (!room || typeof room.on !== "function") {
        // A room with no event surface has no speakers to report; the
        // pills stay at their waiting state, which is at least honest.
        return () => undefined;
      }
      // The agent joins as "interviewer"; the candidate's identity is a
      // user id the page never sees, so the agent's name is the anchor.
      return observeSpeakers(
        room as unknown as SpeakerRoom,
        "interviewer",
        onChange,
      );
    },
    [],
  );

  useEffect(
    () =>
      startLiveConnection({
        sessionId,
        routes,
        connection,
        timeline,
        recovery,
        claim,
        stopHealth,
        stopWatching,
        setHealth,
        setPhase,
        setRecovering,
        setRecovered,
        setSession,
      }),
    [sessionId, routes, stopWatching],
  );

  useEffect(() => {
    if (phase.kind !== "live") return;
    let cancelled = false;
    let reading = false;
    const poll = async (): Promise<void> => {
      if (reading) return;
      reading = true;
      try {
        const current = await routes.read(sessionId);
        if (cancelled || !current) return;
        const finished = [
          "finalizing",
          "evaluating",
          "review_ready",
          "archived",
          "finalization_failed",
          "evaluation_failed",
        ].includes(current.state);
        if (!finished) return;
        // The agent and deadline timer can seal without a browser command.
        // Observe that seal; sending another completion would misattribute it.
        cancelled = true;
        stopWatching();
        recovery.current?.cancel();
        setRecovering(null);
        const live = connection.current;
        connection.current = null;
        try {
          await live?.end();
        } finally {
          setPhase({ kind: "ended" });
          router.replace(routes.completeHref(sessionId));
        }
      } catch {
        // A temporary status-read failure leaves the live conversation intact.
      } finally {
        reading = false;
      }
    };
    const timer = setInterval(() => void poll(), 2500);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [phase.kind, router, sessionId, routes, stopWatching]);

  const endInterview = async (): Promise<void> => {
    stopWatching();
    recovery.current?.cancel();
    setRecovering(null);
    // The goodbye is a durable event; best effort, because leaving must
    // work from a broken connection too.
    timeline.current?.record("session.leave");
    await timeline.current?.flush().catch(() => undefined);
    await connection.current?.end();
    connection.current = null;
    // Seal at wherever the durable timeline stands, then hand over to the
    // receipt. Completion is idempotent to the receipt, so a retry after a
    // flaky request converges. A session that never established (no
    // cursor) has nothing to seal; practice is the honest landing.
    try {
      const session = await routes.read(sessionId);
      if (session.cursor) {
        await routes.complete(
          sessionId,
          session.cursor.connection_epoch,
          session.cursor.accepted_sequence,
        );
      }
      router.push(routes.completeHref(sessionId));
    } catch {
      router.push(routes.completeHref(sessionId));
    }
  };

  if (phase.kind !== "live") {
    return <PhaseNotice phase={phase} routes={routes} sessionId={sessionId} />;
  }

  return (
    <div className="space-y-4">
      {recovered ? (
        <p role="status" className="text-sm text-fg-2">
          Connection restored. Everything you said before the drop was already
          recorded; the interview picks up where it left off.
        </p>
      ) : null}
      {session ? (
        <InterviewSurface
          sessionId={sessionId}
          session={session}
          replay={routes.replay}
          mic={micControl}
          subscribeSpeakers={subscribeSpeakers}
          paused={recovering !== null}
          health={health}
          onEndConfirmed={() => void endInterview()}
          // Releasing the key is the candidate saying they have finished,
          // and the assembler closes their turn on it rather than waiting
          // out a silence. It used to reach only the record, so under an
          // explicit turn mode the interviewer never heard it.
          onDoneSpeaking={() => endAnswer("push_to_talk_released")}
          onDoneAnswering={() => endAnswer("done_answering")}
        />
      ) : (
        // The session read failed but the room is up: the interview works,
        // the framing is missing. A minimal surface beats a refusal.
        <div className="max-w-[560px] space-y-4">
          <p className="rounded-md border border-success-border bg-success-soft px-4 py-3 text-sm text-success-fg">
            You are live. Recording is on, exactly as you consented before
            starting.
          </p>
          <p className="text-sm text-fg-2">
            Your microphone releases the moment you end or leave, whichever
            comes first.
          </p>
          <Button
            type="button"
            size="lg"
            variant="secondary"
            onClick={() => void endInterview()}
          >
            End interview
          </Button>
        </div>
      )}
      {recovering ? (
        <ReconnectionOverlay
          phase={recovering}
          onRetryNow={() => recovery.current?.retryNow()}
          onEndInterview={() => void endInterview()}
        />
      ) : null}
    </div>
  );
}
