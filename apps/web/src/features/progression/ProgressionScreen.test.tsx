import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import type { SkillHistory } from "@/lib/api/skills";

import { ProgressionScreen, TREND_MINIMUM } from "./ProgressionScreen";

/**
 * PRG-04's other half, and the one screen in the prototype whose whole job is
 * to refuse to say more than it knows.
 *
 * The prototype gives it three states rather than two, and the third is the
 * point: a candidate with two readings gets told that two points make a
 * straight line whatever the numbers are, so drawing one would tell them
 * something untrue. That refusal is the thing worth porting, and it is what
 * these tests are mostly about.
 */

function history(
  readings: { at: string; band: string }[],
  name = "Systems design",
): SkillHistory {
  return {
    competencies: [
      {
        competency_id: "systems-design",
        name,
        discipline: "engineering",
        role: "backend",
        standing: "fresh",
        band: readings.at(-1)?.band,
        evidence: readings.map((reading) => ({
          observed_at: reading.at,
          age_days: 10,
          standing: "fresh",
          band: reading.band,
          rubric_reference: "rubric/backend",
          rubric_version: "3.0.0",
        })),
      },
    ],
  };
}

const threeReadings = history([
  { at: "2026-05-01T10:00:00Z", band: "developing" },
  { at: "2026-07-01T10:00:00Z", band: "solid" },
  { at: "2026-09-01T10:00:00Z", band: "strong" },
]);

describe("progression with enough behind it", () => {
  it("shows each reading in the order it was taken, oldest first", () => {
    render(<ProgressionScreen history={threeReadings} />);

    const strip = screen.getByTestId("history-systems-design");
    const bands = within(strip)
      .getAllByRole("listitem")
      .map((item) => item.textContent ?? "");

    expect(bands[0]).toMatch(/developing/i);
    expect(bands[2]).toMatch(/strong/i);
  });

  /**
   * The direction is stated in words rather than drawn, because the readings
   * are bands and a band has no distance. "Up eleven points" is exactly the
   * claim ADR-0015 exists to prevent.
   */
  it("says which way a competency has moved, without inventing a distance", () => {
    render(<ProgressionScreen history={threeReadings} />);

    const summary = screen.getByTestId("direction-systems-design");
    expect(summary).toHaveTextContent(/moved up/i);
    expect(summary.textContent ?? "").not.toMatch(/\d+\s*(points?|%)/i);
  });

  it("says so when a competency has gone the other way, without calling it a failure", () => {
    render(
      <ProgressionScreen
        history={history([
          { at: "2026-05-01T10:00:00Z", band: "strong" },
          { at: "2026-07-01T10:00:00Z", band: "solid" },
          { at: "2026-09-01T10:00:00Z", band: "developing" },
        ])}
      />,
    );

    const summary = screen.getByTestId("direction-systems-design");
    expect(summary).toHaveTextContent(/moved down/i);
    expect(summary.textContent ?? "").not.toMatch(/fail|worse|bad/i);
  });

  it("has no accessibility violations", async () => {
    const { container } = render(<ProgressionScreen history={threeReadings} />);

    expect(await axe(container)).toHaveNoViolations();
  });
});

/**
 * The prototype's `thin` state, and the reason this screen is worth building
 * carefully rather than quickly.
 */
describe("progression with too little behind it", () => {
  it("refuses to call two readings a trend, and says why", () => {
    render(
      <ProgressionScreen
        history={history([
          { at: "2026-05-01T10:00:00Z", band: "developing" },
          { at: "2026-09-01T10:00:00Z", band: "solid" },
        ])}
      />,
    );

    expect(
      screen.getByRole("heading", { name: /not enough .* to show a trend/i }),
    ).toBeInTheDocument();
    expect(screen.getByText(/two points make a straight line/i)).toBeVisible();
    // And no direction claimed from them.
    expect(screen.queryByTestId("direction-systems-design")).toBeNull();
  });

  it("says how many readings it is waiting for", () => {
    render(
      <ProgressionScreen
        history={history([{ at: "2026-05-01T10:00:00Z", band: "solid" }])}
      />,
    );

    expect(
      screen.getByText(new RegExp(`of ${TREND_MINIMUM}`, "i")),
    ).toBeInTheDocument();
  });

  /** Still shows what there is. A refusal to draw a trend is not a blank page. */
  it("still shows the readings it has", () => {
    render(
      <ProgressionScreen
        history={history([{ at: "2026-05-01T10:00:00Z", band: "solid" }])}
      />,
    );

    expect(screen.getByTestId("history-systems-design")).toBeInTheDocument();
  });
});

describe("progression with nothing behind it", () => {
  it("explains that the first session is the baseline", () => {
    render(<ProgressionScreen history={{ competencies: [] }} />);

    expect(screen.getByText(/nothing to plot yet/i)).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /start your first interview/i }),
    ).toHaveAttribute("href", "/practice/new");
  });

  /**
   * A competency the standard names but no session has covered has no readings
   * and therefore no direction. It must not appear as a flat line at the
   * bottom, which is a trend it never had.
   */
  it("does not plot a competency nobody has been asked about", () => {
    render(<ProgressionScreen history={history([])} />);

    expect(screen.queryByTestId("direction-systems-design")).toBeNull();
    expect(screen.getByText(/not been asked about/i)).toBeInTheDocument();
  });
});
