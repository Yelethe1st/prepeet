import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import GoalsPage from "./page";

vi.mock("@/features/goals/GoalsScreen", () => ({
  GoalsScreen: () => <p>the goals</p>,
}));

describe("the goals page", () => {
  it("says what the page is for without counting anything", () => {
    render(<GoalsPage />);

    expect(
      screen.getByRole("heading", { name: /your goals/i }),
    ).toBeInTheDocument();
    expect(screen.getByText("the goals")).toBeInTheDocument();
    // The page's own copy is the last place a reproach could creep in.
    expect(document.body.textContent?.toLowerCase()).not.toContain("streak");
  });
});
