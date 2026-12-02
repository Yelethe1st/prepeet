import type { components } from "@contracts";

import { apiFetch, type ApiPath } from "@/lib/api/client";

/**
 * The screening prepare screen's calls, typed from the contract. Separate
 * from api.ts because the screening and practice surfaces are separate on
 * the server (IAM-06): nothing here reaches a practice route, and nothing in
 * api.ts reaches a screening one.
 */

export type ScreeningSession = components["schemas"]["ScreeningSessionView"];
export type Accommodation = components["schemas"]["Accommodation"];
export type Adjustment = Accommodation["adjustment"];

/** The candidate's own screening session. Polled while it composes. */
export async function getScreeningSession(
  sessionId: string,
): Promise<ScreeningSession> {
  return apiFetch<ScreeningSession>(`/screening/sessions/${sessionId}`);
}

/** The candidate's own adjustment requests for the campaign. */
export async function listAccommodations(
  campaignId: string,
): Promise<Accommodation[]> {
  // Checked against the contract before the query is attached; see
  // fetchDisclosure in features/screening/api.ts for why.
  const path: ApiPath = "/screening/accommodations";
  const list = await apiFetch<components["schemas"]["AccommodationList"]>(
    `${path}?campaignId=${encodeURIComponent(campaignId)}` as ApiPath,
  );
  return list.accommodations;
}

/**
 * Asks for one named adjustment. There is no field for a reason: a form that
 * let a candidate explain why would be a form that asks for a diagnosis.
 */
export async function requestAccommodation(
  campaignId: string,
  adjustment: Adjustment,
): Promise<Accommodation> {
  return apiFetch<Accommodation>("/screening/accommodations", {
    method: "POST",
    body: { campaign_id: campaignId, adjustment },
  });
}
