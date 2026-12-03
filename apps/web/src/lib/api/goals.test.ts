import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "./client";
import {
  createGoal,
  getCadence,
  listDrills,
  listGoals,
  setGoalStatus,
} from "./goals";

vi.mock("./client", () => ({ apiFetch: vi.fn() }));

/**
 * The goals and drills calls.
 *
 * What is worth asserting in a thin wrapper is the address and the verb: a
 * wrong path here is a real defect no screen test catches, because every
 * screen test mocks this module. The one that matters most is the status
 * change, which is a PATCH: a PUT would read as replacing a goal, and
 * replacing a goal is the one thing the server refuses.
 */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the goals calls", () => {
  it("lists the caller's own goals and unwraps them", async () => {
    const goals = [{ goal: { id: "g-1" } }];
    vi.mocked(apiFetch).mockResolvedValue({ goals } as never);

    await expect(listGoals()).resolves.toBe(goals);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/goals");
  });

  it("posts a new goal and answers what the server made of it", async () => {
    const created = { goal: { id: "g-2" } };
    vi.mocked(apiFetch).mockResolvedValue(created as never);
    const goal = {
      origin: "drill" as const,
      origin_reference: "headline_first",
      subject: "delivery_dimension" as const,
      subject_id: "structure",
      target_band: "strong",
    };

    await expect(createGoal(goal)).resolves.toBe(created);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/goals", {
      method: "POST",
      body: goal,
    });
  });

  it("changes a status with PATCH, never a replace", async () => {
    vi.mocked(apiFetch).mockResolvedValue(undefined as never);

    await setGoalStatus("g-1", "paused");

    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/goals/g-1", {
      method: "PATCH",
      body: { status: "paused" },
    });
  });

  it("lists the drills the catalogue offers and unwraps them", async () => {
    const drills = [{ id: "headline_first" }];
    vi.mocked(apiFetch).mockResolvedValue({ drills } as never);

    await expect(listDrills()).resolves.toBe(drills);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/catalog/drills");
  });
});

describe("the cadence call", () => {
  it("reads the caller's own practice cadence", async () => {
    const cadence = { run: 2, last_seven_days: [], as_of: "2026-01-21" };
    vi.mocked(apiFetch).mockResolvedValue(cadence as never);

    await expect(getCadence()).resolves.toBe(cadence);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith("/me/practice/cadence");
  });
});
