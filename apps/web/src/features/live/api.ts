import type { components } from "@contracts";

import { apiFetch, type ApiPath } from "@/lib/api/client";
import type { AckView, WireEvent } from "@/lib/rtc/timeline";

/**
 * The live surface's server calls: the cursor to seal at, the control
 * events the timeline sends, and RTC-03's resume.
 */

export type InterviewSession = components["schemas"]["InterviewSession"];
export type CompletionReceipt = components["schemas"]["CompletionReceipt"];
export type ResumedInterview = components["schemas"]["ResumedInterview"];
type ControlAcknowledgment = components["schemas"]["ControlAcknowledgment"];

/** The session, for the timeline cursor completion seals at. */
export async function getInterview(
  sessionId: string,
): Promise<InterviewSession> {
  return apiFetch<InterviewSession>(`/interviews/${sessionId}`);
}

/**
 * Resume a dropped session into a fresh connection attempt. Refusals carry
 * their codes on the ApiError: SESSION_NOT_RESUMABLE, GRACE_EXPIRED,
 * EPOCH_STALE.
 */
export async function resumeInterview(
  sessionId: string,
): Promise<ResumedInterview> {
  return apiFetch<ResumedInterview>(`/interviews/${sessionId}/resume`, {
    method: "POST",
  });
}

/**
 * Send one control event batch for the epoch, in the exact shape the
 * timeline buffers. The acknowledgment comes back narrowed to what the
 * buffer settles against.
 */
export async function sendEvents(
  sessionId: string,
  epoch: number,
  events: WireEvent[],
): Promise<AckView> {
  const ack = await apiFetch<ControlAcknowledgment>(
    `/interviews/${sessionId}/events`,
    {
      method: "POST",
      body: { connection_epoch: epoch, events },
    },
  );
  return {
    accepted_sequence: ack.accepted_sequence,
    outcomes: ack.outcomes,
  };
}

/**
 * Replay the durable timeline after a cursor. The caption fold consumes
 * this: captions are the transcript read back, never a parallel channel
 * that could disagree with the evidence.
 */
export async function replayEvents(
  sessionId: string,
  afterEpoch: number,
  afterSequence: number,
): Promise<components["schemas"]["ControlEventList"]["events"]> {
  const list = await apiFetch<components["schemas"]["ControlEventList"]>(
    `/interviews/${sessionId}/events?after_epoch=${afterEpoch}&after_sequence=${afterSequence}`,
  );
  return list.events;
}

/**
 * What the live surface names: the persona speaking, the role and shape
 * the session was configured from. The catalogue is the resolver because
 * the session's config records ids, and only ids.
 */
export interface LiveContext {
  personas: components["schemas"]["Persona"][];
  roles: components["schemas"]["CatalogRole"][];
  shapes: components["schemas"]["InterviewShape"][];
}

export async function fetchLiveContext(): Promise<LiveContext> {
  const [personas, roles, shapes] = await Promise.all([
    apiFetch<components["schemas"]["PersonaList"]>("/catalog/personas"),
    apiFetch<components["schemas"]["RoleList"]>("/catalog/roles"),
    apiFetch<components["schemas"]["ShapeList"]>("/catalog/interview-shapes"),
  ]);
  return {
    personas: personas.personas,
    roles: roles.roles,
    shapes: shapes.shapes,
  };
}

/** Seal the session. Idempotent to the receipt. */
export async function completeInterview(
  sessionId: string,
  connectionEpoch: number,
  finalSequence: number,
): Promise<CompletionReceipt> {
  return apiFetch<CompletionReceipt>(`/interviews/${sessionId}/complete`, {
    method: "POST",
    body: {
      connection_epoch: connectionEpoch,
      final_sequence: finalSequence,
    },
  });
}

/**
 * What the live surface needs of a session, whichever mode it is. A practice
 * session's whole record satisfies it; a screening session has no practice
 * selection, so its config is absent rather than invented.
 */
export interface SurfaceSession {
  mode: string;
  config?: {
    minutes?: number;
    persona?: string;
    role?: string;
    shape?: string;
  };
  /**
   * The accessibility choices a practice session was started with (PRO-01).
   * Absent for screening, whose adjustments are the campaign's
   * accommodations and are applied on the server.
   */
  adjustments?: components["schemas"]["SessionAdjustments"];
}

/** Reads the durable timeline after a cursor, on whichever mode's route. */
export type Replay = typeof replayEvents;

// The screening live room's calls (IAM-06): the practice protocol on the
// screening routes, so neither surface reaches the other's sessions.

export type ScreeningSessionView =
  components["schemas"]["ScreeningSessionView"];
export type ScreeningResumed = components["schemas"]["ScreeningResumed"];

/** The candidate's own screening session: its state and cursor. */
export async function getScreeningLive(
  sessionId: string,
): Promise<ScreeningSessionView> {
  return apiFetch<ScreeningSessionView>(`/screening/sessions/${sessionId}`);
}

/** Opens the next connection attempt for a dropped screening interview. */
export async function resumeScreening(
  sessionId: string,
): Promise<ScreeningResumed> {
  return apiFetch<ScreeningResumed>(`/screening/sessions/${sessionId}/resume`, {
    method: "POST",
  });
}

/** Sends one control batch for the screening interview's current epoch. */
export async function sendScreeningEvents(
  sessionId: string,
  epoch: number,
  events: WireEvent[],
): Promise<AckView> {
  const ack = await apiFetch<ControlAcknowledgment>(
    `/screening/sessions/${sessionId}/events`,
    { method: "POST", body: { connection_epoch: epoch, events } },
  );
  return {
    accepted_sequence: ack.accepted_sequence,
    outcomes: ack.outcomes,
  };
}

/** Replays the screening timeline after a cursor. */
export const replayScreeningEvents: Replay = async (
  sessionId,
  afterEpoch,
  afterSequence,
) => {
  // A trailing parameter would swallow a query on the practice paths; this
  // path ends in a fixed segment, so it is checked before the query joins.
  const path: ApiPath = `/screening/sessions/${sessionId}/events`;
  const list = await apiFetch<components["schemas"]["ControlEventList"]>(
    `${path}?after_epoch=${afterEpoch}&after_sequence=${afterSequence}` as ApiPath,
  );
  return list.events;
};

/** Submits the screening interview at the final cursor. */
export async function completeScreening(
  sessionId: string,
  connectionEpoch: number,
  finalSequence: number,
): Promise<CompletionReceipt> {
  return apiFetch<CompletionReceipt>(
    `/screening/sessions/${sessionId}/complete`,
    {
      method: "POST",
      body: {
        connection_epoch: connectionEpoch,
        final_sequence: finalSequence,
      },
    },
  );
}
