/**
 * Is anybody listening: RTC-07's detection.
 *
 * A dropped connection is RTC-03's and has its own recovery. This is the
 * case that recovery cannot see: the candidate's connection is up, but the
 * interviewer is not in the room, because the agent crashed, stalled, or
 * never joined. Without this the candidate answers into silence until the
 * deadline seals the session. A connection that has turned poor is the
 * other early warning: the interviewer may be hearing fragments.
 *
 * The readings are facts, not decisions. The screen decides what to say
 * and what to pause, and the record decides what it means.
 */

/** What the screen is told: two plain facts it can name in words. */
export interface LiveHealth {
  /** The interviewer has been out of the room for longer than a blip. */
  interviewerAbsent: boolean;
  /** The candidate's own connection reads poor or lost. */
  unstable: boolean;
}

/** The structural surface the observer needs; livekit-client's Room has it. */
export interface HealthRoom {
  localParticipant: { identity: string };
  remoteParticipants: Map<string, { identity: string }>;
  on(event: string, handler: (...args: never[]) => void): unknown;
  off(event: string, handler: (...args: never[]) => void): unknown;
}

/**
 * ADR-0012's first tier: a gap under roughly twenty seconds is absorbed and
 * the interview waits, because a hiccup is indistinguishable from thinking.
 * The same window covers an interviewer who has not joined yet, which is a
 * cold start rather than a fault until it lasts longer than that.
 */
export const ABSENT_AFTER_MS = 20_000;

/**
 * Watches the room and reports each change in health. Nothing is reported
 * while all is well, so a healthy interview calls onChange never. Returns
 * the unsubscribe, which also cancels a pending absence.
 */
export function observeHealth(
  room: HealthRoom,
  agentIdentity: string,
  options: {
    onChange: (health: LiveHealth) => void;
    absentAfterMs?: number;
  },
): () => void {
  const absentAfter = options.absentAfterMs ?? ABSENT_AFTER_MS;
  let health: LiveHealth = { interviewerAbsent: false, unstable: false };
  let absence: ReturnType<typeof setTimeout> | undefined;

  const report = (next: LiveHealth): void => {
    if (
      next.interviewerAbsent === health.interviewerAbsent &&
      next.unstable === health.unstable
    ) {
      return;
    }
    health = next;
    options.onChange(health);
  };

  const startAbsence = (): void => {
    if (absence !== undefined) {
      return;
    }
    absence = setTimeout(() => {
      absence = undefined;
      report({ ...health, interviewerAbsent: true });
    }, absentAfter);
  };

  const onConnected = (participant: { identity: string }): void => {
    if (participant.identity !== agentIdentity) {
      return;
    }
    clearTimeout(absence);
    absence = undefined;
    report({ ...health, interviewerAbsent: false });
  };

  const onDisconnected = (participant: { identity: string }): void => {
    if (participant.identity === agentIdentity) {
      startAbsence();
    }
  };

  const onQuality = (
    quality: string,
    participant: { identity: string },
  ): void => {
    if (participant.identity !== room.localParticipant.identity) {
      return;
    }
    report({ ...health, unstable: quality === "poor" || quality === "lost" });
  };

  room.on("participantConnected", onConnected);
  room.on("participantDisconnected", onDisconnected);
  room.on("connectionQualityChanged", onQuality);
  if (!room.remoteParticipants.has(agentIdentity)) {
    startAbsence();
  }

  return () => {
    clearTimeout(absence);
    absence = undefined;
    room.off("participantConnected", onConnected);
    room.off("participantDisconnected", onDisconnected);
    room.off("connectionQualityChanged", onQuality);
  };
}
