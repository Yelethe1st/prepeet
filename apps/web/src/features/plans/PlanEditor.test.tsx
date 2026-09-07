import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { axe } from "vitest-axe";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PlanEditor } from "./PlanEditor";
import type { PlanBody } from "./document";

/**
 * Authoring an interview plan.
 *
 * A dozen numbers in a form, and changing one decides what every future
 * candidate on this plan is asked. The consequence is invisible in the
 * document: a stage taking three competencies looks identical whether the
 * roles it serves hold three or four.
 *
 * So the tests are about the review being the other half of the screen rather
 * than a validation panel, and about the two kinds of finding reading
 * differently. A violation is a refusal. An observation is the author's own
 * trade-off, and an author who reads a trade-off as an error will "fix" a
 * decision they were entitled to make.
 */

const { reviewPlan, draftPlan } = vi.hoisted(() => ({
  reviewPlan: vi.fn(),
  draftPlan: vi.fn(),
}));

vi.mock("./api", () => ({ reviewPlan, draftPlan }));

function body(): PlanBody {
  return {
    schema_version: "2.0",
    shape: "shape_screen",
    time: {
      target_minutes: 25,
      close_reserve_seconds: 120,
      max_overrun_seconds: 300,
    },
    stages: [
      { id: "intro", kind: "opening", min_questions: 1, max_questions: 1 },
      {
        id: "depth",
        kind: "coverage",
        min_questions: 2,
        max_questions: 8,
        max_follow_ups_per_topic: 3,
        coverage_from_role: {
          required: true,
          minimum_opportunities_each: 1,
          max_items: 4,
          exploration_dimensions: ["specific_example"],
        },
      },
      { id: "close", kind: "closing", min_questions: 0, max_questions: 0 },
    ],
    fallback_templates: {
      opening: "Tell me about a piece of work you led.",
      specific_example: "Could you ground that in one example?",
      close: "Thank you, your interview is complete.",
    },
  };
}

function clean() {
  return {
    version: "plan-review-1",
    blocked: false,
    roles_bound: ["rl_a", "rl_b"],
    reachable_per_role: { rl_a: 4, rl_b: 4 },
    budget_fraction: 0.31,
    findings: [],
  };
}

function show() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <PlanEditor
      reference="plan/acme-screen"
      startingBody={body()}
      startingVersion="2.0.0"
    />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  );
}

beforeEach(() => {
  reviewPlan.mockReset();
  draftPlan.mockReset();
  reviewPlan.mockResolvedValue(clean());
});

afterEach(() => {
  vi.clearAllMocks();
});

describe("what this plan would do", () => {
  /**
   * The panel is present from the first render rather than appearing when
   * something is wrong. A panel that only appears on failure teaches an author
   * that silence means approval, which is exactly the reading this screen
   * cannot afford.
   */
  it("shows what the plan would do before anything is changed", async () => {
    show();

    expect(
      screen.getByRole("complementary", { name: /what this plan would do/i }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.getByText(/competencies reached, per role/i),
      ).toBeInTheDocument(),
    );
  });

  /**
   * The number the document never shows. `max_items: 3` says nothing about
   * whether a role holds three competencies or five, and that difference is
   * the whole question.
   */
  it("says how many competencies each role would actually be asked about", async () => {
    show();

    await waitFor(() => expect(screen.getByText("rl_a")).toBeInTheDocument());
    expect(screen.getByText("rl_b")).toBeInTheDocument();
  });

  it("says how much of the interview the required questions use", async () => {
    show();

    await waitFor(() =>
      expect(screen.getByText(/31% of the time/i)).toBeInTheDocument(),
    );
  });
});

describe("the two kinds of finding", () => {
  it("says a violation cannot be saved, and stops it being saved", async () => {
    reviewPlan.mockResolvedValue({
      ...clean(),
      blocked: true,
      findings: [
        {
          code: "UNEQUAL_ACROSS_ROLES",
          severity: "violation",
          detail: "rl_a reaches 4 competencies and rl_b reaches 3",
        },
      ],
    });
    show();

    // Said twice by design: on the finding, and beside the disabled button
    // where somebody looking for why they cannot save will look.
    await waitFor(() =>
      expect(screen.getAllByText(/cannot be saved/i).length).toBeGreaterThan(0),
    );
    expect(
      screen.getByText(/rl_a reaches 4 competencies/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /save this version/i }),
    ).toBeDisabled();
  });

  /**
   * An observation is the author's own trade-off. Rendering it as an error
   * would push somebody into "fixing" a decision they were entitled to make,
   * and the decision it would push them away from is covering fewer
   * competencies in a shorter interview, which is often right.
   */
  it("says an observation is a choice, and does not stop it being saved", async () => {
    reviewPlan.mockResolvedValue({
      ...clean(),
      blocked: false,
      findings: [
        {
          code: "COMPETENCY_UNREACHABLE",
          severity: "observation",
          detail: "role rl_a has 4 competencies and this plan reaches 3",
        },
      ],
    });
    show();

    await waitFor(() =>
      expect(screen.getByText(/your choice to make/i)).toBeInTheDocument(),
    );
    expect(screen.queryByText(/cannot be saved/i)).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /save this version/i }),
    ).toBeEnabled();
  });

  it("shows the code, so a finding can be quoted", async () => {
    reviewPlan.mockResolvedValue({
      ...clean(),
      findings: [
        {
          code: "COMPETENCY_UNREACHABLE",
          severity: "observation",
          detail: "role rl_a reaches 3 of 4",
        },
      ],
    });
    show();

    await waitFor(() =>
      expect(screen.getByText("COMPETENCY_UNREACHABLE")).toBeInTheDocument(),
    );
  });
});

describe("editing", () => {
  /**
   * A plan's numbers look interchangeable and are not, and the help is what
   * tells them apart. An administrator who cannot will reach for whichever is
   * nearest.
   */
  it("says what each number does rather than only naming it", async () => {
    show();

    expect(screen.getByText(/never asked about the rest/i)).toBeInTheDocument();
    expect(screen.getByText(/longer, not broader/i)).toBeInTheDocument();
  });

  /**
   * The property, without asserting the debounce window itself. Reviewing
   * every keystroke would send a request per character and answer about a
   * half-typed number, which reads as the plan flickering between valid and
   * not; what matters is that typing costs fewer checks than characters and
   * that the last value is checked.
   */
  it("checks the settled plan rather than every keystroke", async () => {
    const user = userEvent.setup();
    show();
    await waitFor(() => expect(reviewPlan).toHaveBeenCalled());

    const field = screen.getByLabelText(/interview length/i);
    const before = reviewPlan.mock.calls.length;
    await user.clear(field);
    await user.type(field, "45");

    await waitFor(
      () => expect(reviewPlan.mock.calls.length).toBeGreaterThan(before),
      { timeout: 3000 },
    );
    // Three edits (a clear and two characters) cost fewer than three checks.
    expect(reviewPlan.mock.calls.length - before).toBeLessThan(3);
  });

  /**
   * A published plan is never edited. Offering the version already published
   * would be offering a save the registry refuses, and the refusal would
   * arrive after the author had finished.
   */
  it("suggests a version past the one it started from", () => {
    show();

    expect(screen.getByLabelText(/^version$/i)).toHaveValue("2.0.1");
  });

  it("says the running sessions are unaffected", () => {
    show();

    expect(
      screen.getByText(/keep the version they started on/i),
    ).toBeInTheDocument();
  });
});

describe("when the check itself fails", () => {
  /**
   * "Nothing is shown" and "nothing is wrong" have to stay distinguishable. A
   * failed check that rendered as an empty panel would read as approval.
   */
  it("says nothing shown is a statement about the plan", async () => {
    reviewPlan.mockRejectedValue(new Error("boom"));
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/nothing here is a statement about the plan/i),
      ).toBeInTheDocument(),
    );
  });

  it("says the server still guards the save", async () => {
    reviewPlan.mockRejectedValue(new Error("boom"));
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/guarded by the same check on the server/i),
      ).toBeInTheDocument(),
    );
  });
});

describe("accessibility", () => {
  it("has no violations", async () => {
    const { container } = show();

    await waitFor(() =>
      expect(
        screen.getByText(/competencies reached, per role/i),
      ).toBeInTheDocument(),
    );
    expect(await axe(container)).toHaveNoViolations();
  });
});
