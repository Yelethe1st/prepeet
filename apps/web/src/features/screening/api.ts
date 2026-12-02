import type { components, operations } from "@contracts";

import { apiFetch, type ApiPath } from "@/lib/api/client";

/**
 * The screening candidate's calls, typed from the contract.
 *
 * The invitation token always travels in a body. A token in a path or query
 * of an API call ends up in access logs, and the token is the candidate's
 * whole authority until they accept.
 */

export type InvitationView = components["schemas"]["ScreeningInvitationView"];
export type Disclosure = components["schemas"]["ScreeningDisclosure"];
export type ScreeningStart =
  operations["startScreeningSession"]["requestBody"]["content"]["application/json"];
export type ScreeningSession = components["schemas"]["ScreeningSession"];

/** What the link points at, live or with its ending. Consumes nothing. */
export async function resolveInvitation(
  token: string,
): Promise<InvitationView> {
  return apiFetch<InvitationView>("/screening/invitation/resolve", {
    method: "POST",
    body: { token },
  });
}

/** Consumes the invitation and signs the candidate in, by cookie. */
export async function acceptInvitation(token: string): Promise<unknown> {
  return apiFetch("/screening/invitation/accept", {
    method: "POST",
    body: { token },
  });
}

/** Records the candidate's no. No account is made and no session issued. */
export async function declineInvitation(
  token: string,
): Promise<InvitationView> {
  return apiFetch<InvitationView>("/screening/invitation/decline", {
    method: "POST",
    body: { token },
  });
}

/** The disclosure the campaign pinned, in the employer's published words. */
export async function fetchDisclosure(campaignId: string): Promise<Disclosure> {
  // The path is checked against the contract before the query is attached:
  // ApiPath has no room for a query on a path that ends in a fixed segment,
  // and the paths that take one only do because a trailing parameter
  // swallows it.
  const path: ApiPath = "/screening/disclosure";
  return apiFetch<Disclosure>(
    `${path}?campaignId=${encodeURIComponent(campaignId)}` as ApiPath,
  );
}

/**
 * Starts the interview. The server checks the version and digest against the
 * campaign's pin and the answers against the disclosure's required purposes;
 * a refusal arrives as a field error with its own message.
 */
export async function startScreening(
  start: ScreeningStart,
): Promise<ScreeningSession> {
  return apiFetch<ScreeningSession>("/screening/sessions", {
    method: "POST",
    body: start,
  });
}

export type ScreeningSessionView =
  components["schemas"]["ScreeningSessionView"];
export type ScreeningResult = components["schemas"]["ScreeningResult"];

/** The candidate's own screening session: where it is, and who has it. */
export async function getScreeningSession(
  sessionId: string,
): Promise<ScreeningSessionView> {
  return apiFetch<ScreeningSessionView>(`/screening/sessions/${sessionId}`);
}

/**
 * What the candidate may see of their own result, already filtered by the
 * server to the level the campaign's jurisdiction determination permits.
 */
export async function fetchScreeningResult(
  sessionId: string,
): Promise<ScreeningResult> {
  return apiFetch<ScreeningResult>(`/screening/sessions/${sessionId}/result`);
}
