import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/lib/api/goals";
import type { GoalProgress } from "@/lib/api/goals";

import { GoalsScreen } from "./GoalsScreen";

vi.mock("@/lib/api/goals");

/**
 * The goals screen, and the four silences it has to get right.
 *
 * A goal nobody has measured is not a low band. A goal whose scale moved
 * is incomparable rather than reset. Paused is not failed and retired is
 * not lost. And nothing anywhere counts a week somebody did not practise:
 * the domain has no field for it and this screen must not invent one.
 */

function goal(overrides: Partial<GoalProgress> = {}): GoalProgress {
  return {
    goal: {
      id: "00000000-0000-7000-8000-0000000000c1",
      origin: "drill",
      origin_reference: "headline_first",
      subject: "delivery_dimension",
      subject_id: "structure",
      target_band: "strong",
      rubric_reference: "articulation-profile-v1",
      bands: ["developing", "solid", "strong"],
      status: "active",
      created_at: "2026-09-01T09:00:00Z",
    },
    state: "in_progress",
    current_band: "solid",
    observed_at: "2026-09-08T09:00:00Z",
    evidence_standing: "fresh",
    milestones: [
      {
        band: "solid",
        rubric_reference: "articulation-profile-v1",
        rubric_version: "articulation-features-v2",
        reached_at: "2026-09-08T09:00:00Z",
      },
    ],
    ...overrides,
  };
}

function renderGoals(goals: GoalProgress[]) {
  vi.mocked(api.listGoals).mockResolvedValue(goals);
  return render(<GoalsScreen />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(api.listGoals).mockReset();
  vi.mocked(api.setGoalStatus).mockReset();
});

describe("GoalsScreen", () => {
  it("says what the candidate's own sessions currently say, and what raised the goal", async () => {
    renderGoals([goal()]);

    const card = await screen.findByTestId(
      "goal-00000000-0000-7000-8000-0000000000c1",
    );
    expect(
      within(card).getByTestId("state-00000000-0000-7000-8000-0000000000c1"),
    ).toHaveTextContent(/your own sessions currently put structure at solid/i);
    expect(
      within(card).getByTestId("from-00000000-0000-7000-8000-0000000000c1"),
    ).toHaveTextContent(/headline first drill/i);
    // The scale is on screen, because a band means nothing without it.
    expect(card).toHaveTextContent(/articulation-profile-v1/);
    expect(
      within(card).getByTestId(
        "milestones-00000000-0000-7000-8000-0000000000c1",
      ),
    ).toHaveTextContent(/reached solid/i);
  });

  it("says nothing has measured it yet rather than showing the lowest band", async () => {
    renderGoals([
      goal({
        state: "not_started",
        current_band: undefined,
        reason: "never_observed",
        observed_at: undefined,
        milestones: [],
      }),
    ]);

    const state = await screen.findByTestId(
      "state-00000000-0000-7000-8000-0000000000c1",
    );
    expect(state).toHaveTextContent(/no session has measured structure yet/i);
    expect(state.textContent?.toLowerCase()).not.toContain("developing");
  });

  it("says a thin reading is not a low result", async () => {
    renderGoals([
      goal({
        state: "not_started",
        current_band: undefined,
        reason: "not_assessed",
        milestones: [],
      }),
    ]);

    expect(
      await screen.findByTestId("state-00000000-0000-7000-8000-0000000000c1"),
    ).toHaveTextContent(/nothing here is a low result/i);
  });

  it("says a moved scale is incomparable rather than starting again", async () => {
    renderGoals([
      goal({ state: "incomparable", current_band: undefined, milestones: [] }),
    ]);

    expect(
      await screen.findByTestId("state-00000000-0000-7000-8000-0000000000c1"),
    ).toHaveTextContent(/cannot be compared/i);
  });

  it("keeps paused and retired goals with everything they earned", async () => {
    renderGoals([
      goal({
        goal: {
          ...goal().goal,
          id: "00000000-0000-7000-8000-0000000000c2",
          status: "paused",
        },
      }),
    ]);

    const resting = await screen.findByTestId("resting-goals");
    expect(
      within(resting).getByTestId(
        "milestones-00000000-0000-7000-8000-0000000000c2",
      ),
    ).toHaveTextContent(/reached solid/i);
    // Picking it up again is offered; nothing calls it a failure.
    expect(
      within(resting).getByTestId(
        "resume-00000000-0000-7000-8000-0000000000c2",
      ),
    ).toBeInTheDocument();
    expect(resting.textContent?.toLowerCase()).not.toContain("failed");
  });

  it("pauses a goal and re-reads the list", async () => {
    vi.mocked(api.setGoalStatus).mockResolvedValue(undefined);
    renderGoals([goal()]);

    await userEvent.click(
      await screen.findByTestId("pause-00000000-0000-7000-8000-0000000000c1"),
    );

    await waitFor(() =>
      expect(vi.mocked(api.setGoalStatus)).toHaveBeenCalledWith(
        "00000000-0000-7000-8000-0000000000c1",
        "paused",
      ),
    );
  });

  it("counts nothing the candidate did not do", async () => {
    const { container } = renderGoals([goal()]);
    await screen.findByTestId("goal-00000000-0000-7000-8000-0000000000c1");

    const text = (container.textContent ?? "").toLowerCase();
    for (const forbidden of [
      "streak",
      "missed",
      "overdue",
      "due by",
      "behind",
    ]) {
      expect(text).not.toContain(forbidden);
    }
  });

  it("says a reached goal keeps tracking rather than closing itself", async () => {
    // Reaching a band is not the end of a goal: somebody may keep the
    // target and keep practising, and a screen that closed it for them
    // would be deciding that on their behalf.
    renderGoals([goal({ state: "reached", current_band: "strong" })]);

    const state = await screen.findByTestId(
      "state-00000000-0000-7000-8000-0000000000c1",
    );
    expect(state).toHaveTextContent(/what you were aiming for/i);
    expect(state).toHaveTextContent(/keeps tracking/i);
  });

  it("says nothing has measured it when there is no reason to give", async () => {
    // A state with no reason is a reading the server could not explain,
    // and the screen says the plain thing rather than inventing one.
    renderGoals([
      goal({ state: "not_started", current_band: undefined, milestones: [] }),
    ]);

    expect(
      await screen.findByTestId("state-00000000-0000-7000-8000-0000000000c1"),
    ).toHaveTextContent(/nothing has measured structure yet/i);
  });

  it("labels a competency goal as a competency", async () => {
    renderGoals([
      goal({
        goal: {
          ...goal().goal,
          origin: "gap",
          origin_reference: "",
          subject: "competency",
          subject_id: "systems-design",
        },
      }),
    ]);

    const card = await screen.findByTestId(
      "goal-00000000-0000-7000-8000-0000000000c1",
    );
    expect(card).toHaveTextContent(/competency/i);
    // No drill raised it, so nothing claims one did.
    expect(
      screen.queryByTestId("from-00000000-0000-7000-8000-0000000000c1"),
    ).toBeNull();
  });

  it("retires a goal and keeps what it earned", async () => {
    vi.mocked(api.setGoalStatus).mockResolvedValue(undefined);
    renderGoals([goal()]);

    await userEvent.click(
      await screen.findByTestId("retire-00000000-0000-7000-8000-0000000000c1"),
    );

    await waitFor(() =>
      expect(vi.mocked(api.setGoalStatus)).toHaveBeenCalledWith(
        "00000000-0000-7000-8000-0000000000c1",
        "retired",
      ),
    );
  });

  it("picks a paused goal up again from the resting list", async () => {
    vi.mocked(api.setGoalStatus).mockResolvedValue(undefined);
    renderGoals([goal({ goal: { ...goal().goal, status: "paused" } })]);

    await userEvent.click(
      await screen.findByTestId("resume-00000000-0000-7000-8000-0000000000c1"),
    );

    await waitFor(() =>
      expect(vi.mocked(api.setGoalStatus)).toHaveBeenCalledWith(
        "00000000-0000-7000-8000-0000000000c1",
        "active",
      ),
    );
  });

  it("offers nothing to change on a retired goal", async () => {
    // Retired stays retired: the server refuses to bring one back, and a
    // button that would try is a button that lies about what happens.
    renderGoals([goal({ goal: { ...goal().goal, status: "retired" } })]);

    await screen.findByTestId("goal-00000000-0000-7000-8000-0000000000c1");
    expect(
      screen.queryByTestId("retire-00000000-0000-7000-8000-0000000000c1"),
    ).toBeNull();
    expect(
      screen.queryByTestId("resume-00000000-0000-7000-8000-0000000000c1"),
    ).toBeNull();
  });

  it("explains where a goal comes from when there are none", async () => {
    renderGoals([]);

    expect(
      await screen.findByText(/you have not set a goal yet/i),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/a drill on your delivery page/i),
    ).toBeInTheDocument();
  });

  /**
   * The way out of the empty state pointed at /workspace, which is not a route
   * in this application: there is /workspace/members and /workspace/settings
   * and nothing at the root of either. So the one action on the screen a person
   * sees when they have no goals was a 404, and the copy beside it says a goal
   * comes from a session, which is where it should have gone all along.
   */
  it("sends somebody with no goals to the sessions a goal would come from", async () => {
    renderGoals([]);

    expect(
      await screen.findByRole("link", { name: /sessions/i }),
    ).toHaveAttribute("href", "/practice");
  });

  it("says the goals are unchanged when the list cannot be loaded", async () => {
    vi.mocked(api.listGoals).mockRejectedValue(new Error("offline"));
    render(<GoalsScreen />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    expect(
      await screen.findByText(/stored and unchanged/i, undefined, {
        timeout: 5000,
      }),
    ).toBeInTheDocument();
  });
});
