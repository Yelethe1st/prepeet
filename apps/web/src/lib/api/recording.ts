import type { components } from "@contracts";

import { apiFetch } from "./client";

/** The session's own recording, as links that expire. */
export type RecordingView = components["schemas"]["RecordingView"];

/**
 * Time-bound links to the session's own tracks.
 *
 * Never cached by the client: the links expire, and a cached one is a
 * link that will stop working rather than a permission that will not.
 */
export async function getRecording(
  sessionId: string,
): Promise<RecordingView> {
  return apiFetch<RecordingView>(`/interviews/${sessionId}/recording`);
}
