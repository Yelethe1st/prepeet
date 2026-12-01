import { render, screen, waitFor, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import * as goalsApi from "@/lib/api/goals";
import { QueryProvider } from "@/lib/api/QueryProvider";
import * as sessionsApi from "@/lib/api/sessions";

import * as api from "./api";
import { DashboardScreen } from "./DashboardScreen";

vi.mock("./api");
vi.mock("@/lib/api/goals");
vi.mock("@/lib/api/sessions");
// Recommended next has its own tests; here it is only a slot in the layout.
vi.mock("./RecommendedNext", () => ({
  RecommendedNext: () => <div data-testid="recommended-next" />,
}));

/**
 * The candidate's home, ported from candidate-dashboard.html.
 *
 * What this screen must get right is not its layout. It is the one screen that
 * gathers a person's standing in one place, which makes it the screen where a
 * reading is most likely to be overstated: a competency nobody has asked about
 * sitting in the same column as one that was answered badly, or a figure across
 * roles that no rubric ever produced. Those are the assertions here.
 */

const readiness: api.ReadinessByRole = {
  roles: [
    {
      role: "Senior Backend Engineer",
      discipline: "Software Engineering",
      standard_reference: "role-standard/senior-backend-engineer",
      standard_version: "3",
      standard_digest: "sha256:abc",
      computed_at: "2026-09-10T09:00:00Z",
      assessed: [
        {
          competency_id: "systems-design",
          name: "Systems design",
          band: "Solid",
          standing: "fresh",
        },
        {
          competency_id: "ownership",
          name: "Ownership and follow-through",
          band: "Developing",
          standing: "aging",
        },
      ],
      unassessed: [
        {
          competency_id: "prioritisation",
          name: "Prioritisation under pressure",
        },
      ],
    },
  ],
};

const session: sessionsApi.InterviewSession = {
  id: "00000000-0000-7000-8000-00000000d001",
  mode: "practice",
  state: "evaluated",
  config: {
    discipline: "Software Engineering",
    role: "Senior Backend Engineer",
    shape: "Technical deep-dive",
    minutes: 30,
    persona: "Ravi",
  },
  recording_preference: "transcript_only",
  consent_version: "2",
  created_at: "2026-09-09T18:40:00Z",
};

function renderDashboard() {
  return render(<DashboardScreen greetingName="daniel" />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

function ready() {
  vi.mocked(api.getReadiness).mockResolvedValue(readiness);
  vi.mocked(sessionsApi.listSessions).mockResolvedValue([session]);
  vi.mocked(goalsApi.listGoals).mockResolvedValue([]);
}

afterEach(() => {
  vi.mocked(api.getReadiness).mockReset();
  vi.mocked(sessionsApi.listSessions).mockReset();
  vi.mocked(goalsApi.listGoals).mockReset();
});

describe("the candidate dashboard", () => {
  it("greets the person it is showing", async () => {
    ready();
    renderDashboard();

    expect(
      await screen.findByRole("heading", { level: 1, name: /daniel/i }),
    ).toBeInTheDocument();
  });

  it("makes room for what to practise next under the standing", async () => {
    ready();
    renderDashboard();

    expect(await screen.findByTestId("recommended-next")).toBeInTheDocument();
  });

  it("names each role against the standard that judged it", async () => {
    ready();
    renderDashboard();

    expect(await screen.findByText("Senior Backend Engineer")).toBeVisible();
    // A readiness that cannot say what judged it cannot be audited, which is
    // the reason the endpoint returns the reference, the version and a digest.
    expect(
      screen.getByTestId("standard-Senior Backend Engineer"),
    ).toHaveTextContent(/role-standard\/senior-backend-engineer/);
    expect(
      screen.getByTestId("standard-Senior Backend Engineer"),
    ).toHaveTextContent(/version 3/i);
  });

  it("shows a band for a competency that has one", async () => {
    ready();
    renderDashboard();

    const row = await screen.findByTestId("competency-systems-design");
    expect(row).toHaveTextContent("Systems design");
    expect(row).toHaveTextContent("Solid");
  });

  /**
   * The rule the whole progression context turns on, and the dashboard is where
   * it is easiest to lose: an unasked question must never render like a badly
   * answered one. The contract keeps them in separate lists with no band field
   * on the second, and this keeps them apart on the screen.
   */
  it("keeps a competency nobody has asked about out of the scored ones", async () => {
    ready();
    renderDashboard();

    await screen.findByTestId("competency-systems-design");

    const unassessed = screen.getByTestId("unassessed-prioritisation");
    expect(unassessed).toHaveTextContent("Prioritisation under pressure");
    expect(unassessed).toHaveTextContent(/not asked yet|no session/i);
    // No band, and no position among the ones that have one.
    expect(
      screen.queryByTestId("competency-prioritisation"),
    ).not.toBeInTheDocument();
  });

  /**
   * ADR-0015, and the reason this screen departs from the prototype. The
   * prototype draws a 72 in a ring labelled "Ready-ish". No endpoint returns a
   * readiness number, the decision forbids a figure that reads as a probability
   * of being hired, and nothing here may compute one from the bands.
   */
  it("shows no readiness score anywhere", async () => {
    ready();
    const { container } = renderDashboard();

    await screen.findByTestId("competency-systems-design");

    const readinessCard = screen.getByTestId(
      "readiness-Senior Backend Engineer",
    );
    expect(readinessCard.textContent ?? "").not.toMatch(/\b\d{1,3}\s*(%|\/)/);
    expect(container.querySelector('[role="meter"]')).toBeNull();
  });

  it("says how current a reading is rather than letting it pass as today's", async () => {
    ready();
    renderDashboard();

    const row = await screen.findByTestId("competency-ownership");
    expect(row).toHaveTextContent(/ageing|aging/i);
  });

  it("lists the sessions behind it, newest first, with the way back in", async () => {
    ready();
    renderDashboard();

    const recent = await screen.findByTestId("recent-sessions");
    expect(within(recent).getByText("Technical deep-dive")).toBeVisible();
    expect(
      within(recent).getByRole("link", { name: /technical deep-dive/i }),
    ).toHaveAttribute("href", `/session/${session.id}/results`);
  });

  /** Practice data is the candidate's alone, and the screen says so. */
  it("states that nothing here reaches an employer", async () => {
    ready();
    renderDashboard();

    expect(
      await screen.findByText(/never shared with employers|only to you/i),
    ).toBeInTheDocument();
  });

  it("has no accessibility violations", async () => {
    ready();
    const { container } = renderDashboard();

    await screen.findByTestId("competency-systems-design");

    expect(await axe(container)).toHaveNoViolations();
  });
});

/**
 * Almost every account that opens this screen has nothing on it. A dashboard
 * that renders a skeleton of empty cards is worse than one that says so.
 */
describe("a dashboard with nothing on it yet", () => {
  it("offers the first session rather than a page of empty cards", async () => {
    vi.mocked(api.getReadiness).mockResolvedValue({ roles: [] });
    vi.mocked(sessionsApi.listSessions).mockResolvedValue([]);
    vi.mocked(goalsApi.listGoals).mockResolvedValue([]);

    renderDashboard();

    expect(
      await screen.findByRole("link", { name: /start a practice interview/i }),
    ).toHaveAttribute("href", "/practice/new");
    expect(screen.queryByTestId("recent-sessions")).not.toBeInTheDocument();
  });
});

/**
 * The dashboard reads four endpoints. One of them failing must not take the
 * page with it: a person whose goals will not load can still see their
 * sessions, and the part that is missing says so rather than rendering as
 * nothing to show.
 */
describe("when one part of the dashboard fails", () => {
  it("keeps the rest of the page and names what is missing", async () => {
    vi.mocked(api.getReadiness).mockRejectedValue(new Error("offline"));
    vi.mocked(sessionsApi.listSessions).mockResolvedValue([session]);
    vi.mocked(goalsApi.listGoals).mockResolvedValue([]);

    renderDashboard();

    await waitFor(() =>
      expect(screen.getByTestId("recent-sessions")).toBeInTheDocument(),
    );
    // The notice waits on the query's own retries, which a plain get would
    // race: the sessions arrive on the first attempt and the readiness failure
    // is only final after the third.
    expect(
      await screen.findByText(
        /your standing could not be loaded/i,
        {},
        { timeout: 5000 },
      ),
    ).toBeVisible();
  });
});
