import { render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { ApiError } from "@/lib/api/client";
import * as practiceApi from "@/lib/api/practice";
import { QueryProvider } from "@/lib/api/QueryProvider";

import { RecommendedNext } from "./RecommendedNext";

vi.mock("@/lib/api/practice");

/**
 * The dashboard's "Recommended next", from candidate-dashboard.html.
 *
 * What it must get right is the wording, not the cards. A competency nobody
 * has asked about is a blank and never a weak result; a session that made no
 * room for a requirement says nothing about the candidate; a suggestion from
 * one session says it is one session; and the part of the next session the
 * history did not choose is shown, so the suggestion cannot be read as the
 * whole of it.
 */

function renderNext(): ReturnType<typeof render> {
  return render(<RecommendedNext />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

const suggestions: practiceApi.PracticeSuggestions = {
  personalisation_enabled: true,
  competencies: {
    discipline: "engineering",
    role: "backend-senior",
    role_title: "Senior Backend Engineer",
    covers: ["ownership", "systems-design", "debugging"],
    targeted: [
      {
        competency_id: "systems-design",
        reason: "never_observed",
        standing: "none",
        because: "No session has asked about systems-design yet.",
      },
      {
        competency_id: "ownership",
        reason: "below_band",
        observed_band: "developing",
        observed_at: "2026-11-20T09:00:00Z",
        standing: "fresh",
        because: "The last reading of ownership was developing.",
      },
    ],
    cautious: true,
    caution: "There are only a few comparable readings so far.",
  },
  requirements: [
    {
      requirement_id: "r-1",
      intent: "Open with a headline answer",
      version: 1,
      reason: "partly_shown",
      because: "The last session that looked for it showed 1 of 2 criteria.",
      drills: ["Next time: Lead each answer with a one-sentence headline."],
      last_session_id: "s-1",
      last_observed_at: "2026-11-28T09:00:00Z",
      sessions: 1,
    },
    {
      requirement_id: "r-2",
      intent: "Ask the interviewer a question",
      version: 1,
      reason: "unmeasured",
      because:
        "The last session that looked for it never made room for it, so it is still unmeasured.",
      drills: [],
      last_session_id: "s-2",
      sessions: 0,
    },
  ],
};

afterEach(() => {
  vi.mocked(practiceApi.getPracticeSuggestions).mockReset();
});

describe("recommended next", () => {
  it("explains every targeted competency and shows what the history did not choose", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue(
      suggestions,
    );
    renderNext();

    const card = await screen.findByTestId("competency-suggestion");
    expect(
      within(card).getByText(/for senior backend engineer/i),
    ).toBeInTheDocument();
    expect(within(card).getByText("Not asked yet")).toBeInTheDocument();
    expect(
      within(card).getByText(/No session has asked about systems-design/),
    ).toBeInTheDocument();
    expect(within(card).getByText("Below the top band")).toBeInTheDocument();
    // The breadth the history did not ask for is named, so the targets are
    // never read as the whole session.
    expect(
      within(card).getByText(/also covers debugging/i),
    ).toBeInTheDocument();
    expect(
      within(card).getByText(/only a few comparable readings/),
    ).toBeInTheDocument();
  });

  it("names a never-asked competency without any band", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue(
      suggestions,
    );
    renderNext();

    const blank = await screen.findByTestId("target-systems-design");
    expect(blank).not.toHaveTextContent(/developing|solid|strong/i);
    expect(screen.getByTestId("target-ownership")).toHaveTextContent(
      /developing/,
    );
  });

  it("carries a requirement's drills and links to the session that decided", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue(
      suggestions,
    );
    renderNext();

    const partly = await screen.findByTestId("requirement-suggestion-r-1");
    expect(within(partly).getByText("Partly shown")).toBeInTheDocument();
    expect(
      within(partly).getByText(/Lead each answer with a one-sentence headline/),
    ).toBeInTheDocument();
    expect(
      within(partly).getByRole("link", { name: /the session it is based on/i }),
    ).toHaveAttribute("href", "/session/s-1/results");
  });

  it("words a session that made no room as unmeasured, never as a miss", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue(
      suggestions,
    );
    renderNext();

    const unmeasured = await screen.findByTestId("requirement-suggestion-r-2");
    expect(
      within(unmeasured).getByText("Not measured yet"),
    ).toBeInTheDocument();
    expect(unmeasured).not.toHaveTextContent(/missed|not shown|failed/i);
    expect(within(unmeasured).queryByRole("list")).not.toBeInTheDocument();
  });

  it("labels an untried and a not-shown requirement in their own words", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue({
      personalisation_enabled: true,
      requirements: [
        {
          requirement_id: "r-3",
          intent: "Close the interview well",
          version: 1,
          reason: "untried",
          because: "You have not chosen it for a session yet.",
          drills: [],
          sessions: 0,
        },
        {
          requirement_id: "r-4",
          intent: "Name trade-offs",
          version: 1,
          reason: "not_shown",
          because: "None of its 1 criteria came through.",
          drills: ["Next time: Name what you gave up."],
          last_session_id: "s-4",
          sessions: 2,
        },
      ],
    });
    renderNext();

    expect(await screen.findByText("Not chosen yet")).toBeInTheDocument();
    expect(screen.getByText("Not shown last time")).toBeInTheDocument();
    // No competency suggestion means no competency card, not an empty one.
    expect(
      screen.queryByTestId("competency-suggestion"),
    ).not.toBeInTheDocument();
    expect(
      within(screen.getByTestId("requirement-suggestion-r-3")).queryByRole(
        "link",
      ),
    ).not.toBeInTheDocument();
  });

  it("says plainly when the candidate turned their history off", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue({
      personalisation_enabled: false,
      requirements: [],
    });
    renderNext();

    expect(
      await screen.findByText(/turned off using your practice history/i),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /change this/i })).toHaveAttribute(
      "href",
      "/goals#practice-history",
    );
  });

  it("shows nothing when there is nothing to suggest", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue({
      personalisation_enabled: true,
      requirements: [],
    });
    const { container } = renderNext();

    await vi.waitFor(() =>
      expect(practiceApi.getPracticeSuggestions).toHaveBeenCalled(),
    );
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(container).toBeEmptyDOMElement();
  });

  it("says suggestions failed rather than that there are none", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockRejectedValue(
      new ApiError({ status: 403, code: "FORBIDDEN", message: "no" }),
    );
    renderNext();

    expect(
      await screen.findByText(/suggestions could not be loaded/i),
    ).toBeInTheDocument();
  });

  it("has no detectable accessibility violations", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue(
      suggestions,
    );
    const { container } = renderNext();
    await screen.findByTestId("competency-suggestion");

    expect(await axe(container)).toHaveNoViolations();
  });
});
