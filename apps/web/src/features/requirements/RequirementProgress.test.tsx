import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { RequirementMetric } from "@/lib/api/requirements";

import { RequirementProgress } from "./RequirementProgress";

/**
 * One requirement's progress (PRG-06's seventh box).
 *
 * Every series says what it measures, what it compares, which criteria
 * version and how many sessions it rests on. Sessions that gave no fair
 * chance are counted apart and never as failures, and series for another
 * role, shape or criteria version stay separate rather than averaged.
 */

function metric(overrides: Partial<RequirementMetric> = {}): RequirementMetric {
  return {
    requirement_id: "00000000-0000-7000-8000-0000000000a1",
    criterion_version: 2,
    role_id: "rl_swe",
    role_title: "Senior Backend Engineer",
    shape_id: "shape_behavioural",
    shape_title: "Behavioural",
    definition:
      "The share of comparable sessions in which every criterion of this requirement was demonstrated, counting a partial result as half.",
    comparison_basis:
      "role rl_swe, shape shape_behavioural, criterion version 2",
    assessed: 2,
    not_assessable: 1,
    achieved: 1,
    partially_achieved: 1,
    not_demonstrated: 0,
    sufficiency: "insufficient",
    rate: 0.75,
    first_observed_at: "2026-11-01T09:00:00Z",
    last_observed_at: "2026-11-28T09:00:00Z",
    evidence_standing: "fresh",
    ...overrides,
  };
}

describe("a requirement's progress", () => {
  it("renders nothing before any session has measured it", () => {
    const { container } = render(<RequirementProgress metrics={[]} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("names what each series compares and the criteria version", () => {
    render(<RequirementProgress metrics={[metric()]} />);

    expect(
      screen.getByText("Senior Backend Engineer, Behavioural"),
    ).toBeInTheDocument();
    expect(screen.getByText("criteria version 2")).toBeInTheDocument();
  });

  it("counts results in sessions rather than as a score", () => {
    render(<RequirementProgress metrics={[metric()]} />);

    expect(screen.getByTestId("metric-result")).toHaveTextContent(
      "Achieved in 1 of 2 sessions, partly in 1.",
    );
    expect(document.body.textContent).not.toMatch(/75|%/);
  });

  it("counts a session with no fair chance apart, never as a failure", () => {
    render(<RequirementProgress metrics={[metric()]} />);

    expect(screen.getByTestId("metric-unassessable")).toHaveTextContent(
      "1 session gave no fair chance to show it, so it is not counted.",
    );
  });

  it("says how far it is from a trend while too few sessions are in", () => {
    render(<RequirementProgress metrics={[metric()]} />);

    expect(
      screen.getByRole("img", { name: "2 of 3 sessions towards a trend" }),
    ).toBeInTheDocument();
  });

  it("says when there are enough sessions to read a trend", () => {
    render(
      <RequirementProgress
        metrics={[
          metric({
            assessed: 4,
            achieved: 3,
            partially_achieved: 0,
            not_demonstrated: 1,
            not_assessable: 0,
            sufficiency: "sufficient",
          }),
        ]}
      />,
    );

    expect(screen.getByTestId("metric-result")).toHaveTextContent(
      "Achieved in 3 of 4 sessions, not shown in 1.",
    );
    expect(
      screen.getByText("Enough sessions to read a trend."),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("metric-unassessable")).not.toBeInTheDocument();
  });

  it("says nothing has been measured when every session gave no fair chance", () => {
    render(
      <RequirementProgress
        metrics={[
          metric({
            assessed: 0,
            achieved: 0,
            partially_achieved: 0,
            not_assessable: 2,
            rate: undefined,
          }),
        ]}
      />,
    );

    expect(screen.getByTestId("metric-result")).toHaveTextContent(
      "No session has measured this yet.",
    );
    expect(screen.getByTestId("metric-unassessable")).toHaveTextContent(
      "2 sessions gave no fair chance to show it, so they are not counted.",
    );
  });

  it("dates evidence that has aged", () => {
    render(
      <RequirementProgress
        metrics={[metric({ evidence_standing: "stale" })]}
      />,
    );

    expect(screen.getByTestId("metric-evidence")).toHaveTextContent(
      "Last measured 28 November 2026, long enough ago that it may not reflect you now.",
    );
  });

  it("keeps the definition and basis one step away", () => {
    render(<RequirementProgress metrics={[metric()]} />);

    const details = screen.getByText("How this is measured").closest("details");
    expect(details).not.toBeNull();
    expect(
      within(details as HTMLElement).getByText(
        /counting a partial result as half/,
      ),
    ).toBeInTheDocument();
    expect(
      within(details as HTMLElement).getByText(
        "Compared across: role rl_swe, shape shape_behavioural, criterion version 2",
      ),
    ).toBeInTheDocument();
  });

  it("keeps incomparable sessions as separate series and says so", () => {
    render(
      <RequirementProgress
        metrics={[
          metric(),
          metric({ shape_id: "shape_technical", shape_title: "Technical" }),
        ]}
      />,
    );

    expect(screen.getAllByTestId("metric-series")).toHaveLength(2);
    expect(
      screen.getByText(
        "Sessions for a different role, interview shape or criteria version are kept apart, never averaged.",
      ),
    ).toBeInTheDocument();
  });
});
