import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";
import * as api from "@/lib/api/requirements";
import type { PersonalRequirement } from "@/lib/api/requirements";

import { RequirementsPanel } from "./RequirementsPanel";

vi.mock("@/lib/api/requirements");

/**
 * The candidate's personal requirements (PRG-06).
 *
 * Three things this panel has to get right. What a requirement resolved to
 * is shown before any session uses it, so a draft is confirmed rather than
 * silently active. A reframing stays on the requirement, so a substitution
 * can always be read again. And a refusal says why in the rule's own words,
 * with the request kept so it can be rewritten rather than retyped.
 */

function requirement(
  overrides: Partial<PersonalRequirement> = {},
): PersonalRequirement {
  return {
    id: "00000000-0000-7000-8000-0000000000d1",
    intent: "Greet the interviewer properly",
    status: "active",
    version: 1,
    criteria: [
      {
        id: "greeting",
        statement: "Open with a greeting that acknowledges the interviewer.",
        observable:
          "The first turn contains a greeting addressed to the interviewer.",
      },
    ],
    created_at: "2026-11-30T09:00:00Z",
    ...overrides,
  };
}

function renderPanel() {
  return render(<RequirementsPanel />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

beforeEach(() => {
  vi.mocked(api.listRequirements).mockResolvedValue([]);
  vi.mocked(api.listRequirementMetrics).mockResolvedValue([]);
  vi.mocked(api.setRequirementStatus).mockResolvedValue(undefined);
  vi.mocked(api.eraseRequirement).mockResolvedValue(undefined);
});

afterEach(() => {
  vi.mocked(api.listRequirements).mockReset();
  vi.mocked(api.listRequirementMetrics).mockReset();
  vi.mocked(api.createRequirement).mockReset();
  vi.mocked(api.setRequirementStatus).mockReset();
  vi.mocked(api.eraseRequirement).mockReset();
});

describe("writing a requirement", () => {
  it("shows what it resolved to and asks before any session uses it", async () => {
    const draft = requirement({ status: "draft" });
    vi.mocked(api.createRequirement).mockResolvedValue(draft);
    renderPanel();
    const user = userEvent.setup();

    await user.type(
      await screen.findByRole("textbox", {
        name: /what should a session look for/i,
      }),
      "Greet the interviewer properly",
    );
    vi.mocked(api.listRequirements).mockResolvedValue([draft]);
    await user.click(
      screen.getByRole("button", { name: /see what this looks for/i }),
    );

    expect(vi.mocked(api.createRequirement)).toHaveBeenCalledWith(
      "Greet the interviewer properly",
    );
    const card = await screen.findByTestId(`requirement-${draft.id}`);
    expect(within(card).getByText(/open with a greeting/i)).toBeInTheDocument();
    expect(within(card).getByText(/not used yet/i)).toBeInTheDocument();

    await user.click(within(card).getByRole("button", { name: /use this/i }));
    expect(vi.mocked(api.setRequirementStatus)).toHaveBeenCalledWith(
      draft.id,
      "active",
    );
  });

  it("says why a request was refused, and keeps it to rewrite", async () => {
    vi.mocked(api.createRequirement).mockRejectedValue(
      new ApiError({
        status: 400,
        code: "REQUIREMENT_PROHIBITED",
        message: "How somebody speaks is not something this system judges.",
      }),
    );
    renderPanel();
    const user = userEvent.setup();

    const field = await screen.findByRole("textbox", {
      name: /what should a session look for/i,
    });
    await user.type(field, "Do I have a neutral accent?");
    await user.click(
      screen.getByRole("button", { name: /see what this looks for/i }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /how somebody speaks is not something this system judges/i,
    );
    expect(field).toHaveValue("Do I have a neutral accent?");
  });

  it("does not send an empty request", async () => {
    renderPanel();
    const user = userEvent.setup();

    await screen.findByRole("textbox", {
      name: /what should a session look for/i,
    });
    await user.click(
      screen.getByRole("button", { name: /see what this looks for/i }),
    );

    expect(vi.mocked(api.createRequirement)).not.toHaveBeenCalled();
  });
});

describe("the requirements already written", () => {
  it("keeps a reframing readable on the requirement", async () => {
    vi.mocked(api.listRequirements).mockResolvedValue([
      requirement({
        intent: "Sound less nervous",
        reframing: "Emotional state is not inferred from voice or delivery.",
        prohibited: "emotional state",
      }),
    ]);
    renderPanel();

    expect(
      await screen.findByText(/emotional state is not inferred/i),
    ).toBeInTheDocument();
  });

  it("pauses an active requirement and retires one", async () => {
    const active = requirement();
    vi.mocked(api.listRequirements).mockResolvedValue([active]);
    renderPanel();
    const user = userEvent.setup();

    const card = await screen.findByTestId(`requirement-${active.id}`);
    await user.click(within(card).getByRole("button", { name: /pause/i }));
    expect(vi.mocked(api.setRequirementStatus)).toHaveBeenCalledWith(
      active.id,
      "paused",
    );
    await user.click(within(card).getByRole("button", { name: /retire/i }));
    expect(vi.mocked(api.setRequirementStatus)).toHaveBeenCalledWith(
      active.id,
      "retired",
    );
  });

  it("resumes a paused requirement", async () => {
    const paused = requirement({ status: "paused" });
    vi.mocked(api.listRequirements).mockResolvedValue([paused]);
    renderPanel();
    const user = userEvent.setup();

    const card = await screen.findByTestId(`requirement-${paused.id}`);
    await user.click(
      within(card).getByRole("button", { name: /use it again/i }),
    );
    expect(vi.mocked(api.setRequirementStatus)).toHaveBeenCalledWith(
      paused.id,
      "active",
    );
  });

  it("erases a requirement only after saying what erasure removes", async () => {
    const retired = requirement({ status: "retired" });
    vi.mocked(api.listRequirements).mockResolvedValue([retired]);
    renderPanel();
    const user = userEvent.setup();

    const card = await screen.findByTestId(`requirement-${retired.id}`);
    await user.click(within(card).getByRole("button", { name: /erase/i }));
    expect(vi.mocked(api.eraseRequirement)).not.toHaveBeenCalled();
    const confirm = await within(card).findByRole("button", {
      name: /erase it and its results/i,
    });
    expect(
      within(card).getByText(/every result recorded against it/i),
    ).toBeInTheDocument();
    await user.click(confirm);
    await waitFor(() =>
      expect(vi.mocked(api.eraseRequirement)).toHaveBeenCalledWith(retired.id),
    );
    // Its results went with it, so the progress is read again.
    await waitFor(() =>
      expect(vi.mocked(api.listRequirementMetrics)).toHaveBeenCalledTimes(2),
    );
  });

  it("says plainly when the list could not be loaded", async () => {
    vi.mocked(api.listRequirements).mockRejectedValue(
      new ApiError({ status: 403, code: "FORBIDDEN", message: "no" }),
    );
    renderPanel();

    expect(await screen.findByText(/could not be loaded/i)).toBeInTheDocument();
  });
});

describe("a requirement's progress", () => {
  const other = "00000000-0000-7000-8000-0000000000d2";

  it("shows each requirement only its own series", async () => {
    vi.mocked(api.listRequirements).mockResolvedValue([
      requirement(),
      requirement({ id: other, intent: "Close the interview clearly" }),
    ]);
    vi.mocked(api.listRequirementMetrics).mockResolvedValue([
      {
        requirement_id: "00000000-0000-7000-8000-0000000000d1",
        criterion_version: 1,
        role_id: "rl_swe",
        role_title: "Senior Backend Engineer",
        shape_id: "shape_behavioural",
        shape_title: "Behavioural",
        definition: "The share of comparable sessions.",
        comparison_basis:
          "role rl_swe, shape shape_behavioural, criterion version 1",
        assessed: 1,
        not_assessable: 0,
        achieved: 1,
        partially_achieved: 0,
        not_demonstrated: 0,
        sufficiency: "insufficient",
        evidence_standing: "fresh",
      },
    ]);
    renderPanel();

    const greeting = await screen.findByTestId(
      "requirement-00000000-0000-7000-8000-0000000000d1",
    );
    expect(
      await within(greeting).findByText("Achieved in 1 of 1 session."),
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId(`requirement-${other}`)).queryByLabelText(
        "Progress",
      ),
    ).not.toBeInTheDocument();
  });

  it(
    "keeps the requirements usable when progress cannot be loaded",
    // The provider retries an ordinary failure twice before giving up.
    { timeout: 10_000 },
    async () => {
      vi.mocked(api.listRequirements).mockResolvedValue([requirement()]);
      vi.mocked(api.listRequirementMetrics).mockRejectedValue(
        new Error("offline"),
      );
      renderPanel();

      expect(
        await screen.findByText(
          "Progress could not be loaded. Your results are stored and unchanged.",
          undefined,
          { timeout: 5000 },
        ),
      ).toBeInTheDocument();
      expect(
        screen.getByText("Greet the interviewer properly"),
      ).toBeInTheDocument();
    },
  );
});
