import type { components } from "@contracts";

import { apiFetch } from "@/lib/api/client";

/**
 * The workspace's interview plan library.
 *
 * A plan decides what a candidate is asked, so every call here carries the
 * review with it: what a draft would do, what a refusal objected to, and what
 * a body would do before anybody commits to it.
 */

export type PlanVersion = components["schemas"]["PlanVersion"];
export type PlanReview = components["schemas"]["PlanReview"];
export type PlanFinding = components["schemas"]["PlanFinding"];

/** The workspace's own plans and the platform's templates, marked apart. */
export async function fetchPlans(): Promise<PlanVersion[]> {
  const library =
    await apiFetch<components["schemas"]["PlanLibrary"]>("/tenant/plans");
  return library.plans;
}

/**
 * What sitting this plan would be like, without writing anything.
 *
 * Called as an author edits. A plan that would be refused comes back with
 * `blocked` true rather than as an error: typing towards a valid plan passes
 * through invalid states, and a preview that failed on each of them would be a
 * preview nobody could use.
 */
export async function reviewPlan(body: unknown): Promise<PlanReview> {
  return apiFetch<PlanReview>("/tenant/plans/review", {
    method: "POST",
    body: { body },
  });
}

/**
 * Write a new version.
 *
 * There is no edit. A change to a published plan is a draft of the same
 * reference at a new version, which is what keeps "what was this candidate
 * asked" answerable after the plan has moved on.
 */
export async function draftPlan(request: {
  reference: string;
  version: string;
  schema_version: string;
  body: unknown;
}): Promise<PlanVersion> {
  return apiFetch<PlanVersion>("/tenant/plans", {
    method: "POST",
    body: request,
  });
}

/** Move a plan along its lifecycle. The server knows the order. */
export async function advancePlan(
  planId: string,
  step: "submit" | "approve" | "publish" | "retire",
): Promise<PlanVersion> {
  return apiFetch<PlanVersion>(`/tenant/plans/${planId}/lifecycle`, {
    method: "POST",
    body: { step },
  });
}
