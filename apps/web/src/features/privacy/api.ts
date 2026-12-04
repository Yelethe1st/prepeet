import type { components, operations } from "@contracts";

import { apiFetch } from "@/lib/api/client";

/**
 * A person's requests about their own data, typed from the contract. The
 * requester is always the session: nothing here can name anyone else.
 */

export type DataRequest = components["schemas"]["DataRequest"];
export type DataRequestKind = DataRequest["kind"];
export type FileDataRequest =
  operations["fileDataRequest"]["requestBody"]["content"]["application/json"];

/** The caller's requests, newest first, each with its progress. */
export async function listDataRequests(): Promise<DataRequest[]> {
  const list =
    await apiFetch<components["schemas"]["DataRequestList"]>(
      "/me/data-requests",
    );
  return list.requests;
}

/** Files one request. A correction carries what is wrong; nothing else does. */
export async function fileDataRequest(
  request: FileDataRequest,
): Promise<DataRequest> {
  return apiFetch<DataRequest>("/me/data-requests", {
    method: "POST",
    body: request,
  });
}

export type DataExport = components["schemas"]["DataExport"];

/**
 * The copy one export request produced, through the person's own session.
 * The content is the exact text the digest was taken over.
 */
export async function downloadDataExport(
  requestId: string,
): Promise<DataExport> {
  return apiFetch<DataExport>(`/me/data-requests/${requestId}/export`);
}

export type ImprovementConsent = components["schemas"]["ImprovementConsent"];
export type ImprovementWithdrawal =
  components["schemas"]["ImprovementWithdrawal"];

/**
 * The practice sessions the person let Prepeet learn from (SEC-04), each
 * with its standing now.
 */
export async function listImprovementConsents(): Promise<ImprovementConsent[]> {
  const list = await apiFetch<components["schemas"]["ImprovementConsentList"]>(
    "/me/improvement-consents",
  );
  return list.consents;
}

/**
 * Withdraws one session's improvement consent. The answer says in words what
 * the withdrawal stopped and what it kept.
 */
export async function withdrawImprovementConsent(
  sessionId: string,
): Promise<ImprovementWithdrawal> {
  return apiFetch<ImprovementWithdrawal>(
    `/me/improvement-consents/${sessionId}/withdraw`,
    { method: "POST" },
  );
}
