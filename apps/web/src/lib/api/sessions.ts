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
