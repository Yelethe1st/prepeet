import type { components } from "@contracts";

import { apiFetch } from "@/lib/api/client";

/** The candidate's own confidence, before and after one practice session. */
export type SessionConfidence = components["schemas"]["SessionConfidence"];
export type ConfidencePhase = "before" | "after";

/** The ratings the candidate has given for a session, if any. */
export async function getConfidence(
  sessionId: string,
): Promise<SessionConfidence> {
  return apiFetch<SessionConfidence>(`/interviews/${sessionId}/confidence`);
}

/**
 * Record or change one phase's rating. A second answer replaces the first,
 * because the answer is the candidate's own to correct.
 */
export async function rateConfidence(
  sessionId: string,
  phase: ConfidencePhase,
  rating: number,
): Promise<SessionConfidence> {
  return apiFetch<SessionConfidence>(
    `/interviews/${sessionId}/confidence/${phase}`,
    { method: "PUT", body: { rating } },
  );
}
