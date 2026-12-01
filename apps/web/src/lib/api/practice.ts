import type { components } from "@contracts";

import { apiFetch } from "./client";

/** What the next practice session could focus on, and why. */
export type PracticeSuggestions = components["schemas"]["PracticeSuggestions"];
/** One requirement worth choosing again. */
export type RequirementSuggestion =
  components["schemas"]["RequirementSuggestion"];
/** One competency a next session should reach first. */
export type CompetencyTarget = components["schemas"]["CompetencyTarget"];
/** Everything held about the candidate's practice. */
export type PracticeHistory = components["schemas"]["PracticeHistory"];

/**
 * Suggestions from the candidate's own history. With personalisation off
 * nothing is read from it, and `personalisation_enabled` says so.
 */
export async function getPracticeSuggestions(): Promise<PracticeSuggestions> {
  return apiFetch<PracticeSuggestions>("/me/practice/suggestions");
}

/**
 * Turn the use of practice history on or off. Off stops it shaping sessions
 * and suggestions without deleting anything.
 */
export async function setPersonalisation(enabled: boolean): Promise<boolean> {
  const body = await apiFetch<components["schemas"]["PracticePersonalisation"]>(
    "/me/practice/personalisation",
    { method: "PUT", body: { enabled } },
  );
  return body.enabled;
}

/** Everything held, as one moment: the same answer to read and to download. */
export async function getPracticeHistory(): Promise<PracticeHistory> {
  return apiFetch<PracticeHistory>("/me/practice/history");
}
