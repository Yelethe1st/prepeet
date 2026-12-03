import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import CompletePage from "./page";

vi.mock("@/features/confidence/ConfidenceCheck", () => ({
  ConfidenceCheck: ({
    sessionId,
    phase,
  }: {
    sessionId: string;
    phase: string;
  }) => (
    <p>
      confidence {phase} {sessionId}
    </p>
  ),
}));
vi.mock("@/features/complete/CompleteScreen", () => ({
  CompleteScreen: ({ sessionId }: { sessionId: string }) => (
    <p>status for {sessionId}</p>
  ),
}));

describe("the complete page", () => {
  it("hands the routed session id to the screen", async () => {
    render(await CompletePage({ params: Promise.resolve({ id: "ses-7" }) }));

    expect(
      screen.getByRole("heading", { name: /session finished/i }),
    ).toBeInTheDocument();
    expect(screen.getByText("status for ses-7")).toBeInTheDocument();
    // The optional self-rating, asked again now that it is over.
    expect(screen.getByText("confidence after ses-7")).toBeInTheDocument();
  });
});
