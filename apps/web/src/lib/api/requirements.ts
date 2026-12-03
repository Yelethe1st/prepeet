import type { components } from "@contracts";

import { apiFetch } from "./client";

/** What the candidate asked a session to look for, and what it resolved to. */
export type PersonalRequirement = components["schemas"]["PersonalRequirement"];
/** A requirement as one session pinned it. */
export type PinnedRequirement = components["schemas"]["PinnedRequirement"];
/** One requirement's progress over comparable sessions. */
export type RequirementMetric = components["schemas"]["RequirementMetric"];

/** Every requirement, at its current version, retired ones included. */
export async function listRequirements(): Promise<PersonalRequirement[]> {
  const body =
    await apiFetch<components["schemas"]["PersonalRequirementList"]>(
      "/me/requirements",
    );
  return body.requirements;
}

/**
 * Write a requirement in the candidate's own words. It comes back as a
 * draft with the criteria it resolved to, or the call fails with
 * REQUIREMENT_PROHIBITED or REQUIREMENT_UNCLEAR and the reason to show.
 */
export async function createRequirement(
  intent: string,
): Promise<PersonalRequirement> {
  return apiFetch<PersonalRequirement>("/me/requirements", {
    method: "POST",
    body: { intent },
  });
}

/** Rewrite a requirement as its next version. */
export async function reviseRequirement(
  requirementId: string,
  intent: string,
): Promise<PersonalRequirement> {
  return apiFetch<PersonalRequirement>(`/me/requirements/${requirementId}`, {
    method: "PUT",
    body: { intent },
  });
}

/** Activate, pause or retire. Only an active requirement can be chosen. */
export async function setRequirementStatus(
  requirementId: string,
  status: "active" | "paused" | "retired",
): Promise<void> {
  await apiFetch<void>(`/me/requirements/${requirementId}`, {
    method: "PATCH",
    body: { status },
  });
}

/** Erase a requirement and every result recorded against it. */
export async function eraseRequirement(requirementId: string): Promise<void> {
  await apiFetch<void>(`/me/requirements/${requirementId}`, {
    method: "DELETE",
  });
}

/**
 * Progress on every requirement: one series per requirement, criteria
 * version, role and interview shape, each with its definition and basis.
 */
export async function listRequirementMetrics(): Promise<RequirementMetric[]> {
  const body = await apiFetch<components["schemas"]["RequirementMetricList"]>(
    "/me/practice/requirement-metrics",
  );
  return body.metrics;
}
