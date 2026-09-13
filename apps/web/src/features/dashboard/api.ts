import type { components } from "@contracts";

import { apiFetch } from "@/lib/api/client";

/** Readiness per role, each against the standard that judged it. */

export type ReadinessByRole = components["schemas"]["ReadinessByRole"];
export type RoleReadiness = components["schemas"]["RoleReadiness"];
export type AssessedCompetency = components["schemas"]["AssessedCompetency"];
export type UnassessedCompetency =
  components["schemas"]["UnassessedCompetency"];

/**
 * The caller's readiness, one entry per role.
 *
 * `skills/api.ts` said this function was deliberately absent because no screen
 * rendered readiness and a client function nothing calls is code that cannot be
 * wrong in a way anybody notices. The dashboard is that screen.
 *
 * It lives here rather than beside the skills reader because the dashboard is
 * what calls it, and the two endpoints answer different questions: skills is
 * every competency with its evidence, readiness is per role against a pinned
 * standard. Nothing in the response can hold a figure spanning two roles, and
 * nothing here invents one.
 */
export async function getReadiness(): Promise<ReadinessByRole> {
  return apiFetch<ReadinessByRole>("/me/progression/readiness");
}
