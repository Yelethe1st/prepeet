import type { components } from "@contracts";

import { apiFetch } from "./client";

/**
 * The candidate's own competency history, as the contract describes it.
 *
 * Here rather than in `features/skills` because two screens read it: skills
 * answers "where do I stand" and progression answers "which way has it gone",
 * and both are the same evidence in a different order. A second reader serving
 * the same rows in a different shape would be two things to keep in step, and
 * the first time they disagreed a candidate would be shown two different
 * histories of themselves.
 */

export type SkillHistory = components["schemas"]["SkillHistory"];
export type SkillStanding = components["schemas"]["SkillStanding"];
export type SkillEvidence = components["schemas"]["SkillEvidence"];

/** Every competency with the readings behind it, newest first. */
export async function getSkills(): Promise<SkillHistory> {
  return apiFetch<SkillHistory>("/me/progression/skills");
}

// getReadiness is not here: it is in features/dashboard/api.ts, beside the one
// screen that reads it. This module holds what more than one feature needs.
