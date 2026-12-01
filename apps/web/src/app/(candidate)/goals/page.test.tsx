import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import GoalsPage from "./page";

vi.mock("@/features/goals/GoalsScreen", () => ({
  GoalsScreen: () => <p>the goals</p>,
}));
vi.mock("@/features/requirements/RequirementsPanel", () => ({
  RequirementsPanel: () => <p>the requirements</p>,
}));
vi.mock("@/features/requirements/PracticeHistoryPanel", () => ({
  PracticeHistoryPanel: () => <p>the history</p>,
}));

describe("the goals page", () => {
  it("says what the page is for without counting anything", () => {
    render(<GoalsPage />);

    expect(
      screen.getByRole("heading", { name: /your goals/i }),
    ).toBeInTheDocument();
    expect(screen.getByText("the goals")).toBeInTheDocument();
    // Personal requirements sit beside goals, under their own heading.
    expect(
      screen.getByRole("heading", { name: /what your sessions look for/i }),
    ).toBeInTheDocument();
    expect(screen.getByText("the requirements")).toBeInTheDocument();
    // The history is reachable by the anchor the dashboard links to.
    const history = screen.getByRole("heading", {
      name: /your practice history/i,
    });
    expect(history.closest("section")).toHaveAttribute(
      "id",
      "practice-history",
    );
    expect(screen.getByText("the history")).toBeInTheDocument();
    // The page's own copy is the last place a reproach could creep in.
    expect(document.body.textContent?.toLowerCase()).not.toContain("streak");
  });
});
