import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";

import { RequirementOutcomes } from "./RequirementOutcomes";
import * as api from "./api";
import type { SessionRequirementOutcome } from "./api";

vi.mock("./api");

/**
 * What the session showed about the requirements the candidate chose
 * (PRG-06).
 *
 * The case that matters most is not assessable: a session that never made
 * room for a requirement says so in words, with no outcome that reads like a
 * low result. Achieved and partial results point at the turns that show
 * them, and a missing criterion comes with something to do next time.
 */

function outcome(
  overrides: Partial<SessionRequirementOutcome>,
): SessionRequirementOutcome {
  return {
    requirement_id: "00000000-0000-7000-8000-0000000000d1",
    version: 1,
    intent: "Greet the interviewer",
    criteria: [
      { id: "greeting", statement: "Open with a greeting.", observable: "x" },
    ],
    judged: true,
    outcome: "achieved",
    demonstrated: ["greeting"],
    missing: [],
    evidence: ["turn:6"],
    next_actions: [],
    ...overrides,
  };
}

function renderOutcomes(
  outcomes: SessionRequirementOutcome[],
  onJump = vi.fn(),
) {
  vi.mocked(api.getRequirementOutcomes).mockResolvedValue(outcomes);
  render(<RequirementOutcomes sessionId="ses-1" onJump={onJump} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
  return onJump;
}

afterEach(() => {
  vi.mocked(api.getRequirementOutcomes).mockReset();
});

describe("requirement outcomes", () => {
  it("says a requirement was shown and points at the turn that shows it", async () => {
    const onJump = renderOutcomes([outcome({})]);
    const user = userEvent.setup();

    const entry = await screen.findByTestId(
      "requirement-outcome-00000000-0000-7000-8000-0000000000d1",
    );
    expect(
      within(entry).getByText(/shown in this session/i),
    ).toBeInTheDocument();
    await user.click(within(entry).getByRole("button", { name: /turn 6/i }));
    expect(onJump).toHaveBeenCalledWith(6);
  });

  it("marks which criteria were shown and which were missing, with what to do", async () => {
    renderOutcomes([
      outcome({
        outcome: "partially_achieved",
        criteria: [
          {
            id: "greeting",
            statement: "Open with a greeting.",
            observable: "x",
          },
          { id: "questions", statement: "Ask a question.", observable: "x" },
        ],
        demonstrated: ["greeting"],
        missing: ["questions"],
        next_actions: ["Next time: Ask a question."],
      }),
    ]);

    expect(await screen.findByText(/partly shown/i)).toBeInTheDocument();
    expect(
      screen.getByText(/open with a greeting/i).closest("li"),
    ).toHaveTextContent(/shown/i);
    expect(
      screen.getByText(/^ask a question\.$/i).closest("li"),
    ).toHaveTextContent(/not shown/i);
    expect(screen.getByText(/next time: ask a question/i)).toBeInTheDocument();
  });

  it("says a session that made no room is not a result, never a low one", async () => {
    renderOutcomes([
      outcome({
        outcome: "not_assessable",
        reason: "no_fair_opportunity",
        demonstrated: [],
        evidence: [],
        next_actions: ["Try a shape or a duration that makes room for it."],
      }),
    ]);

    const entry = await screen.findByTestId(
      "requirement-outcome-00000000-0000-7000-8000-0000000000d1",
    );
    expect(within(entry).getByText(/not assessed/i)).toBeInTheDocument();
    expect(
      within(entry).getByText(/never made room for this/i),
    ).toBeInTheDocument();
    expect(within(entry).queryByText(/not shown/i)).toBeNull();
  });

  it("says when a requirement is still being judged", async () => {
    renderOutcomes([
      outcome({
        judged: false,
        outcome: undefined,
        demonstrated: [],
        evidence: [],
      }),
    ]);

    expect(await screen.findByText(/still being read/i)).toBeInTheDocument();
  });

  it("shows nothing for a session that chose no requirements", async () => {
    renderOutcomes([]);

    await vi.waitFor(() =>
      expect(api.getRequirementOutcomes).toHaveBeenCalled(),
    );
    expect(
      screen.queryByRole("heading", { name: /you asked this session/i }),
    ).toBeNull();
  });
});
