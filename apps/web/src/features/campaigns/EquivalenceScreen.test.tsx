import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { axe } from "vitest-axe";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";

import { EquivalenceScreen } from "./EquivalenceScreen";

/**
 * Criterion 17's screen.
 *
 * Three things it must never do, each worse than showing nothing: render an
 * indeterminate campaign as a pass, show anything about how a candidate
 * answered, and drop a session whose record could not be read.
 *
 * The third is the subtle one. A screen that quietly omits what it could not
 * load shows a campaign that looks more equal than anybody knows it to be, and
 * the omission leaves no trace: the reader sees fewer findings and a smaller
 * count, and nothing says why.
 */

const { fetchEquivalence } = vi.hoisted(() => ({
  fetchEquivalence: vi.fn(),
}));

vi.mock("./api", () => ({ fetchEquivalence }));

function wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function show() {
  return render(<EquivalenceScreen campaignId="camp-1" />, { wrapper });
}

function report(overrides: Record<string, unknown> = {}) {
  return {
    version: "campaign-equivalence-1",
    campaign_id: "00000000-0000-7000-8000-00000000c123",
    status: "equivalent",
    sessions_compared: 3,
    plans: [],
    divergences: [],
    ...overrides,
  };
}

beforeEach(() => {
  fetchEquivalence.mockReset();
});

afterEach(() => {
  vi.clearAllMocks();
});

describe("the equivalence report", () => {
  it("shows a loading state while it is being computed", () => {
    fetchEquivalence.mockReturnValue(new Promise(() => {}));
    show();

    expect(screen.getByText(/loading/i)).toBeInTheDocument();
  });

  it("never renders an indeterminate campaign as a pass", async () => {
    // The failure this screen exists to avoid. A campaign nobody measured must
    // not reach a recruiter as anything a reasonable person reads as "fair".
    fetchEquivalence.mockResolvedValue(
      report({ status: "indeterminate", sessions_compared: 1 }),
    );
    show();

    await waitFor(() =>
      expect(screen.getByText(/cannot be assessed/i)).toBeInTheDocument(),
    );
    expect(screen.getByText(/Not a pass/i)).toBeInTheDocument();
    // And nothing anywhere claims equivalence.
    expect(
      screen.queryByText(/Every candidate was offered the same interview/i),
    ).not.toBeInTheDocument();
  });

  it("says a single interview cannot be compared against anything", async () => {
    fetchEquivalence.mockResolvedValue(
      report({ status: "indeterminate", sessions_compared: 1 }),
    );
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/trivially equal to itself/i),
      ).toBeInTheDocument(),
    );
  });

  it("says plainly when no interview has begun", async () => {
    fetchEquivalence.mockResolvedValue(
      report({ status: "indeterminate", sessions_compared: 0 }),
    );
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/No interview in this campaign has begun/i),
      ).toBeInTheDocument(),
    );
  });

  it("distinguishes a defect from an incident and from a candidate's decision", async () => {
    // The separation the screen is read for. Three findings that look alike in
    // the data and call for three different responses.
    fetchEquivalence.mockResolvedValue(
      report({
        status: "not_equivalent",
        sessions_compared: 4,
        divergences: [
          {
            kind: "required_item_missed",
            cause: "controller_or_plan",
            reason_code: "REQUIRED_ITEM_NOT_OFFERED",
            item_id: "collaboration",
            session_ids: ["00000000-0000-7000-8000-00000000a001"],
            explanation: "offered to others and not to this one",
          },
          {
            kind: "explained_shortfall",
            cause: "technical_incident",
            reason_code: "REQUIRED_ITEM_UNREACHED_WITH_REASON",
            item_id: "collaboration",
            session_ids: ["00000000-0000-7000-8000-00000000a002"],
            explanation: "a connection failure took the opportunity away",
          },
          {
            kind: "explained_shortfall",
            cause: "candidate_decision",
            reason_code: "REQUIRED_ITEM_UNREACHED_WITH_REASON",
            item_id: "collaboration",
            session_ids: ["00000000-0000-7000-8000-00000000a003"],
            explanation: "the candidate chose to move on",
          },
        ],
      }),
    );
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/The system did not get there/i),
      ).toBeInTheDocument(),
    );
    expect(screen.getByText(/A technical failure/i)).toBeInTheDocument();
    expect(
      screen.getByText(/The candidate's own decision/i),
    ).toBeInTheDocument();
    // Only the first is named as the thing to act on.
    expect(screen.getByText(/Act on this/i)).toBeInTheDocument();
    expect(
      screen.getByText(/the only cause that is a defect/i),
    ).toBeInTheDocument();
  });

  it("shows the stable reason code, the coverage item and the sessions", async () => {
    // The code is what a dashboard groups by and what somebody quotes in a
    // ticket, so it has to be on the screen and selectable.
    fetchEquivalence.mockResolvedValue(
      report({
        status: "not_equivalent",
        sessions_compared: 2,
        divergences: [
          {
            kind: "required_item_missed",
            cause: "controller_or_plan",
            reason_code: "REQUIRED_ITEM_NOT_OFFERED",
            item_id: "systems-design",
            session_ids: ["00000000-0000-7000-8000-00000000a001"],
            explanation: "offered to others and not to this one",
          },
        ],
      }),
    );
    show();

    await waitFor(() =>
      expect(screen.getByText("REQUIRED_ITEM_NOT_OFFERED")).toBeInTheDocument(),
    );
    expect(screen.getByText("systems-design")).toBeInTheDocument();
    expect(
      screen.getByText("00000000-0000-7000-8000-00000000a001"),
    ).toBeInTheDocument();
  });

  it("never omits a session whose record could not be read", async () => {
    // The quiet failure. A screen that drops what it could not load shows a
    // campaign that looks more equal than anybody knows it to be.
    fetchEquivalence.mockResolvedValue(
      report({
        status: "indeterminate",
        sessions_compared: 2,
        divergences: [
          {
            kind: "session_unreadable",
            cause: "missing_data",
            reason_code: "SESSION_RECORD_UNREADABLE",
            session_ids: ["00000000-0000-7000-8000-00000000a009"],
            explanation: "this interview's record could not be read",
          },
        ],
      }),
    );
    show();

    // Matched more than once by design: the cause label and the finding's own
    // explanation both say it, which is the repetition a reader wants here.
    await waitFor(() =>
      expect(
        screen.getAllByText(/record could not be read/i).length,
      ).toBeGreaterThan(0),
    );
    expect(
      screen.getByText("00000000-0000-7000-8000-00000000a009"),
    ).toBeInTheDocument();
    expect(screen.getByText(/Investigate/i)).toBeInTheDocument();
  });

  it("names every plan version the campaign ran", async () => {
    // Two plan versions is the incompatible-plan case, and the digests are the
    // only way a reviewer can check the claim afterwards.
    fetchEquivalence.mockResolvedValue(
      report({
        status: "indeterminate",
        sessions_compared: 2,
        plans: [
          {
            reference: "plan/shape_technical",
            digest: "sha256:aaa",
            session_ids: ["00000000-0000-7000-8000-00000000a001"],
          },
          {
            reference: "plan/shape_technical",
            digest: "sha256:bbb",
            session_ids: ["00000000-0000-7000-8000-00000000a002"],
          },
        ],
        divergences: [
          {
            kind: "plan_differs",
            cause: "incomparable_plans",
            reason_code: "CAMPAIGN_PLANS_DIFFER",
            session_ids: [
              "00000000-0000-7000-8000-00000000a001",
              "00000000-0000-7000-8000-00000000a002",
            ],
            explanation: "candidates sat two different interviews",
          },
        ],
      }),
    );
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/2 different interviews were run/i),
      ).toBeInTheDocument(),
    );
    expect(screen.getByText("sha256:aaa")).toBeInTheDocument();
    expect(screen.getByText("sha256:bbb")).toBeInTheDocument();
    // The cause label, which the plans heading also happens to phrase this way.
    expect(screen.getAllByText(/different interviews/i).length).toBeGreaterThan(
      1,
    );
  });

  it("shows nothing about how anybody answered", async () => {
    // The reader is the same person deciding whether to advance a candidate.
    fetchEquivalence.mockResolvedValue(
      report({
        status: "not_equivalent",
        sessions_compared: 3,
        divergences: [
          {
            kind: "required_item_missed",
            cause: "controller_or_plan",
            reason_code: "REQUIRED_ITEM_NOT_OFFERED",
            item_id: "collaboration",
            session_ids: ["00000000-0000-7000-8000-00000000a001"],
            explanation: "offered to others and not to this one",
          },
        ],
      }),
    );
    const { container } = show();

    await waitFor(() =>
      expect(screen.getByText("REQUIRED_ITEM_NOT_OFFERED")).toBeInTheDocument(),
    );
    const text = container.textContent ?? "";
    for (const forbidden of [
      "score",
      "band",
      "rank",
      "rating",
      "strong",
      "weak",
      "better",
      "worse",
    ]) {
      expect(text.toLowerCase()).not.toContain(forbidden);
    }
  });

  it("treats a refused read as absence rather than as a failure to retry", async () => {
    // A fairness report about another company's hiring is the document
    // somebody would most want. The refusal must not confirm the campaign
    // exists, and offering a retry would invite exactly that probing.
    fetchEquivalence.mockRejectedValue(
      new ApiError({ status: 404, message: "not found", requestId: "req-1" }),
    );
    show();

    await waitFor(() =>
      expect(
        screen.getByText(/no campaign at that address/i),
      ).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: /try again/i })).toBeNull();
  });

  it("offers a retry when the report itself failed", async () => {
    fetchEquivalence.mockRejectedValue(
      new ApiError({ status: 500, message: "boom", requestId: "req-2" }),
    );
    show();

    await waitFor(() =>
      expect(screen.getByText(/could not be produced/i)).toBeInTheDocument(),
    );
    expect(
      screen.getByRole("button", { name: /try again/i }),
    ).toBeInTheDocument();
    expect(screen.getByText("req-2")).toBeInTheDocument();
  });

  it("has no accessibility violations", async () => {
    fetchEquivalence.mockResolvedValue(
      report({
        status: "not_equivalent",
        sessions_compared: 3,
        plans: [
          {
            reference: "plan/shape_technical",
            digest: "sha256:aaa",
            session_ids: ["00000000-0000-7000-8000-00000000a001"],
          },
        ],
        divergences: [
          {
            kind: "required_item_missed",
            cause: "controller_or_plan",
            reason_code: "REQUIRED_ITEM_NOT_OFFERED",
            item_id: "collaboration",
            session_ids: ["00000000-0000-7000-8000-00000000a001"],
            explanation: "offered to others and not to this one",
          },
        ],
      }),
    );
    const { container } = show();

    await waitFor(() =>
      expect(screen.getByText("REQUIRED_ITEM_NOT_OFFERED")).toBeInTheDocument(),
    );
    expect(await axe(container)).toHaveNoViolations();
  });
});
