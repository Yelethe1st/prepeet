"use client";

/**
 * The parts of the live room (T-15): the connection lifecycle as a hook, and
 * the named explanation for every phase that is not a running interview.
 * Split out of LiveScreen.tsx, whose component was 556 lines; moved unchanged
 * except for the names that now arrive as arguments.
 */

import { ApiError } from "@/lib/api/client";
import {
  ConnectionFailure,
  connectLive,
  type LiveConnection,
} from "@/lib/rtc/connection";
import { consumeGrant } from "@/lib/rtc/grant";
import {
  observeHealth,
  type HealthRoom,
  type LiveHealth,
} from "@/lib/rtc/health";
import {
  latencyProbeEnabled,
  startLatencyProbe,
  type ProbeRoom,
} from "@/lib/rtc/latency-probe";
import { Recovery, type RecoveryPhase } from "@/lib/rtc/recovery";
import { claimLiveTab, type Claim } from "@/lib/rtc/tab-lock";
import { Timeline } from "@/lib/rtc/timeline";

import type { Dispatch, RefObject, SetStateAction } from "react";
import type { LiveApi, LiveSession, Phase } from "./LiveScreen";

/** What startLiveConnection is handed: the screen's refs and setters. */
interface LiveConnectionWiring {
  sessionId: string;
  routes: LiveApi;
  connection: RefObject<LiveConnection | null>;
  timeline: RefObject<Timeline | null>;
  recovery: RefObject<Recovery | null>;
  claim: RefObject<Claim | null>;
  stopHealth: RefObject<(() => void) | null>;
  stopWatching: () => void;
  setHealth: Dispatch<SetStateAction<LiveHealth | undefined>>;
  setPhase: Dispatch<SetStateAction<Phase>>;
  setRecovering: Dispatch<
    SetStateAction<Extract<
      RecoveryPhase,
      { kind: "reconnecting" | "exhausted" }
    > | null>
  >;
  setRecovered: Dispatch<SetStateAction<boolean>>;
  setSession: Dispatch<SetStateAction<LiveSession | null>>;
}

/**
 * Joining, recovery and teardown of the live room: the body of the effect
 * LiveScreen runs on mount, moved here whole. A plain function rather than a
 * hook, because it writes to the refs it is handed, which a hook may not; the
 * screen calls it from its own effect, with the dependencies it always had,
 * and the cleanup it returns still releases the microphone on any navigation
 * away.
 */
export function startLiveConnection({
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
}: LiveConnectionWiring): () => void {
  let cancelled = false;

  const connect = async (grant: {
    url: string;
    token: string;
  }): Promise<void> => {
    const live = await connectLive(grant, {
      onEnded: () => {
        if (!cancelled) {
          setPhase({ kind: "ended" });
        }
      },
      onDropped: () => {
        if (!cancelled) {
          setRecovered(false);
          recovery.current?.begin("connection_lost");
        }
      },
    });
    if (cancelled) {
      void live.end();
      throw new ConnectionFailure("unreachable", new Error("cancelled"));
    }
    connection.current = live;
    watchHealth(live);
  };

  // Each change in health is shown and recorded. The record is the
  // timeline's existing connection.degraded event, so an interview that
  // ran with nobody listening says so in its own evidence rather than
  // reading as a candidate who went quiet.
  const watchHealth = (live: LiveConnection): void => {
    stopWatching();
    setHealth(undefined);
    const room = live.room as unknown as Partial<HealthRoom>;
    if (!room.remoteParticipants || !room.localParticipant?.identity) {
      // A room with no participant surface cannot be watched; the screen
      // stays on its plain connected state, which is at least honest.
      return;
    }
    // ICT-21's latency probe, in a harness build only. Started and stopped
    // with the health watcher, since both live exactly as long as one room.
    const stopProbe = latencyProbeEnabled()
      ? startLatencyProbe(live.room as unknown as ProbeRoom, "interviewer")
      : undefined;
    const stopObserving = observeHealth(room as HealthRoom, "interviewer", {
      // No cancelled guard: every path that cancels stops this watcher
      // first, so a reading never arrives after the screen has gone.
      onChange: (next) => {
        setHealth(next);
        timeline.current?.record("connection.degraded", {
          interviewer: next.interviewerAbsent ? "absent" : "present",
          connection: next.unstable ? "unstable" : "stable",
        });
        void timeline.current?.flush().catch(() => undefined);
      },
    });
    stopHealth.current = () => {
      stopObserving();
      stopProbe?.();
    };
  };

  // Opens the control timeline at the epoch the server says this
  // connection speaks, wires the recovery chain to it, and delivers the
  // established event that moves the interview to running.
  const open = (epoch: number): void => {
    const line = new Timeline({
      post: (forEpoch, events) => routes.send(sessionId, forEpoch, events),
      epoch,
    });
    timeline.current = line;
    recovery.current = new Recovery({
      resume: async () => {
        const resumed = await routes.resume(sessionId);
        return {
          grant: {
            url: resumed.realtime.url,
            token: resumed.realtime.token,
          },
          epoch: resumed.epoch ?? epoch + 1,
          previousAccepted: resumed.acceptedSequence,
        };
      },
      reconnect: connect,
      timeline: line,
      refusalCode: (error) => (error instanceof ApiError ? error.code : ""),
      onPhase: (next) => {
        if (cancelled) {
          return;
        }
        switch (next.kind) {
          case "reconnecting":
          case "exhausted":
            setRecovering(next);
            return;
          case "recovered":
            setRecovering(null);
            setRecovered(true);
            return;
          case "expired":
            setRecovering(null);
            setPhase({ kind: "expired" });
            return;
          case "superseded":
            setRecovering(null);
            setPhase({ kind: "superseded" });
            return;
          case "unresumable":
            setRecovering(null);
            setPhase({ kind: "unresumable" });
            return;
        }
      },
    });
    line.record("connection.established");
    void line.flush().catch(() => undefined);
  };

  const joinWithGrant = async (grant: {
    url: string;
    token: string;
  }): Promise<void> => {
    await connect(grant);
    // The epoch this connection speaks comes from the session, not from
    // anything remembered locally: the server's record is the record. A
    // read that fails does not block joining; start opens epoch one.
    let epoch = 1;
    try {
      const current = await routes.read(sessionId);
      epoch = current?.cursor?.connection_epoch ?? 1;
      if (current && !cancelled) {
        setSession(current);
      }
    } catch {
      // The default stands.
    }
    open(epoch);
    setPhase({ kind: "live" });
  };

  // No stashed grant: a refresh, a restored laptop, an expired pass. The
  // session is still the server's, so resume is the front door back in.
  const joinByResume = async (): Promise<void> => {
    let resumed: Awaited<ReturnType<LiveApi["resume"]>>;
    try {
      resumed = await routes.resume(sessionId);
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "";
      if (code === "SESSION_NOT_RESUMABLE") {
        setPhase({ kind: "no-grant" });
      } else if (code === "GRACE_EXPIRED") {
        setPhase({ kind: "expired" });
      } else if (code === "EPOCH_STALE") {
        setPhase({ kind: "superseded" });
      } else {
        setPhase({ kind: "failed", failure: "unreachable" });
      }
      return;
    }
    await connect({
      url: resumed.realtime.url,
      token: resumed.realtime.token,
    });
    if (!cancelled) {
      if (resumed.session) {
        setSession(resumed.session);
      } else {
        // The answer carried no session; the framing is a read away, and
        // a failed read leaves the minimal surface rather than no room.
        void routes
          .read(sessionId)
          .then((current) => {
            if (!cancelled) setSession(current);
          })
          .catch(() => undefined);
      }
    }
    open(resumed.epoch ?? 1);
    setPhase({ kind: "live" });
  };

  const mount = async (): Promise<void> => {
    // One session, one live tab: ask before joining, and refuse rather
    // than supersede an interview mid-sentence in another tab.
    const held = await claimLiveTab(sessionId);
    if (cancelled) {
      held.release();
      return;
    }
    claim.current = held;
    if (!held.granted) {
      setPhase({ kind: "occupied" });
      return;
    }

    const grant = consumeGrant(sessionId);
    try {
      if (grant) {
        await joinWithGrant({ url: grant.url, token: grant.token });
      } else {
        await joinByResume();
      }
    } catch (error) {
      if (!cancelled) {
        setPhase({
          kind: "failed",
          failure:
            error instanceof ConnectionFailure ? error.kind : "unreachable",
        });
      }
    }
  };

  void mount();

  return () => {
    cancelled = true;
    stopWatching();
    recovery.current?.cancel();
    claim.current?.release();
    claim.current = null;
    // Navigation away is a teardown like any other: the microphone does
    // not survive the component.
    void connection.current?.end();
    connection.current = null;
  };
}

/** The named explanation for every phase that is not a running interview. */
export function PhaseNotice({
  phase,
  routes,
  sessionId,
}: {
  phase: Exclude<Phase, { kind: "live" }>;
  routes: LiveApi;
  sessionId: string;
}) {
  if (phase.kind === "connecting") {
    return (
      <p role="status" className="text-sm text-fg-2">
        Connecting to your interview. Nothing is recorded until you are in.
      </p>
    );
  }

  if (phase.kind === "occupied") {
    return (
      <div role="alert" className="max-w-[480px] space-y-2">
        <h2 className="text-base font-semibold">
          This interview is open in another tab
        </h2>
        <p className="text-sm text-fg-2">
          One connection holds an interview at a time, so nothing you say
          arrives twice. Continue in the tab that has it; this one can be
          closed.
        </p>
      </div>
    );
  }

  if (phase.kind === "no-grant") {
    return (
      <div role="alert" className="max-w-[480px] space-y-2">
        <h2 className="text-base font-semibold">
          There is no live pass for this session
        </h2>
        <p className="text-sm text-fg-2">
          A pass is issued when you press start and works for one join. Nothing
          about your session is lost.
        </p>
        <a
          className="text-sm font-semibold text-primary underline"
          href={routes.prepareHref(sessionId)}
        >
          Back to the prepare screen
        </a>
      </div>
    );
  }

  if (phase.kind === "expired") {
    return (
      <div role="alert" className="max-w-[480px] space-y-2">
        <h2 className="text-base font-semibold">
          The reconnection window has passed
        </h2>
        <p className="text-sm text-fg-2">
          Everything you said before the connection dropped was kept and is
          being finalized. The interruption is recorded as an interruption,
          never as a poor answer, and what happens next is shown with your
          session.
        </p>
        <a
          className="text-sm font-semibold text-primary underline"
          href={routes.completeHref(sessionId)}
        >
          See where your session stands
        </a>
      </div>
    );
  }

  if (phase.kind === "superseded") {
    return (
      <div role="alert" className="max-w-[480px] space-y-2">
        <h2 className="text-base font-semibold">
          Another connection took over this interview
        </h2>
        <p className="text-sm text-fg-2">
          The interview continues where it was resumed, and nothing said here
          after the takeover was recorded twice. If that was not you, end the
          interview from the device that has it.
        </p>
      </div>
    );
  }

  if (phase.kind === "unresumable") {
    return (
      <div role="alert" className="max-w-[480px] space-y-2">
        <h2 className="text-base font-semibold">
          This interview is not running any more
        </h2>
        <p className="text-sm text-fg-2">
          It may have finished or been finalized while this tab was away.
          Everything you said in it was kept.
        </p>
        <a
          className="text-sm font-semibold text-primary underline"
          href={routes.completeHref(sessionId)}
        >
          See where your session stands
        </a>
      </div>
    );
  }

  if (phase.kind === "failed") {
    return (
      <Failed
        failure={phase.failure}
        prepareHref={routes.prepareHref(sessionId)}
      />
    );
  }

  // ended: the only kind left.
  return (
    <div className="max-w-[480px] space-y-2">
      <h2 className="text-base font-semibold">The connection has ended</h2>
      <p className="text-sm text-fg-2">
        Your microphone is off. Everything you said was kept.
      </p>
    </div>
  );
}

function Failed({
  failure,
  prepareHref,
}: {
  failure: ConnectionFailure["kind"];
  prepareHref: string;
}) {
  const named: Record<
    ConnectionFailure["kind"],
    { what: string; recovery: string }
  > = {
    unauthorized: {
      what: "Your live pass has expired",
      recovery:
        "Passes are short-lived on purpose. Go back to the prepare screen and press start again; nothing you set up is lost.",
    },
    microphone: {
      what: "The microphone could not be opened",
      recovery:
        "Allow the microphone for this site in your browser's permissions, then return to the prepare screen; its device check will confirm the fix.",
    },
    unreachable: {
      what: "We could not reach the interview server",
      recovery:
        "Check your connection and try again from the prepare screen. If your network blocks WebRTC, a different network is the fastest fix.",
    },
  };
  const message = named[failure];

  return (
    <div role="alert" className="max-w-[480px] space-y-2">
      <h2 className="text-base font-semibold">{message.what}</h2>
      <p className="text-sm text-fg-2">{message.recovery}</p>
      <p className="text-sm text-fg-2">Nothing was recorded.</p>
      <a
        className="text-sm font-semibold text-primary underline"
        href={prepareHref}
      >
        Back to the prepare screen
      </a>
    </div>
  );
}
