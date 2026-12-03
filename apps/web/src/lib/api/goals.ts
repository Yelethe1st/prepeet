import type { components } from "@contracts";

import { apiFetch } from "./client";

/** The candidate's own targets and what their evidence says. */
export type GoalProgress = components["schemas"]["GoalProgress"];
export type NewGoal = components["schemas"]["NewGoal"];
export type Drill = components["schemas"]["Drill"];
export type PracticeCadence = components["schemas"]["PracticeCadence"];

/** Every goal, with the band its own evidence currently reaches. */
export async function listGoals(): Promise<GoalProgress[]> {
  const body = await apiFetch<components["schemas"]["GoalList"]>("/me/goals");
  return body.goals;
}

/**
 * Set a goal. The scale is the server's: a client naming its own bands
 * could set a target on a scale nothing measures.
 */
export async function createGoal(goal: NewGoal): Promise<GoalProgress> {
  return apiFetch<GoalProgress>("/me/goals", { method: "POST", body: goal });
}

/** Pause, resume or retire. The only edit a goal admits. */
export async function setGoalStatus(
  goalId: string,
  status: "active" | "paused" | "retired",
): Promise<void> {
  await apiFetch<void>(`/me/goals/${goalId}`, {
    method: "PATCH",
    body: { status },
  });
}

/** The practice drills the catalogue offers. */
export async function listDrills(): Promise<Drill[]> {
  const body =
    await apiFetch<components["schemas"]["DrillList"]>("/catalog/drills");
  return body.drills;
}

/**
 * How regularly the caller has practised: weeks in a row, the longest run,
 * and the days practised in the last seven. Counts only what they did.
 */
export async function getCadence(): Promise<PracticeCadence> {
  return apiFetch<PracticeCadence>("/me/practice/cadence");
}
