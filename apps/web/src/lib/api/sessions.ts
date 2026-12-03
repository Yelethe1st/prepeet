import type { components } from "@contracts";

import { apiFetch } from "./client";

/**
 * The session history's read.
 *
 * Here rather than in `features/sessions` because two screens read it: the
 * history at /practice and the recent list on the dashboard. A feature
 * importing another feature is how two features become one, so the reader for
 * a shared endpoint belongs with the client, beside goals, which is read from
 * the same two places for the same reason.
 */

export type InterviewSession = components["schemas"]["InterviewSession"];

/** Every session the caller owns, newest first, every state included. */
export async function listSessions(): Promise<InterviewSession[]> {
  const body = await apiFetch<{ sessions: InterviewSession[] }>("/me/sessions");
  return body.sessions;
}

export type PracticeSessionErased =
  components["schemas"]["PracticeSessionErased"];

/**
 * Deletes one of the caller's practice sessions, its retakes and everything
 * derived from them. Irreversible, so the server asks for a recent sign-in
 * and answers STEP_UP_REQUIRED otherwise.
 */
export async function deleteSession(
  sessionId: string,
): Promise<PracticeSessionErased> {
  return apiFetch<PracticeSessionErased>(`/interviews/${sessionId}`, {
    method: "DELETE",
  });
}
