import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import * as api from "@/lib/api/goals";
import type { PracticeCadence } from "@/lib/api/goals";

import { CadenceCard } from "./CadenceCard";

vi.mock("@/lib/api/goals");

/**
 * The weekly cadence card (PRG-03's second box).
 *
 * Streaks encourage without shaming. Every sentence here is about what the
 * candidate did; a lapsed run reads as resting with the best run kept, a
 * candidate who has never practised is not told they are behind, and the
 * empty days of the week are drawn as nothing rather than as misses.
 */

function cadence(overrides: Partial<PracticeCadence> = {}): PracticeCadence {
  return {
    run: 3,
    longest_run: 5,
    weeks_practised: 9,
    active_this_week: true,
    resting: false,
    last_practised_at: "2026-01-20T18:30:00Z",
    // Wednesday 21 January 2026; the seven days run Thursday 15 to today.
    last_seven_days: ["2026-01-16", "2026-01-19", "2026-01-20"],
    as_of: "2026-01-21",
    ...overrides,
  };
}

function renderCard(value: PracticeCadence | Error) {
  if (value instanceof Error) {
    vi.mocked(api.getCadence).mockRejectedValue(value);
  } else {
    vi.mocked(api.getCadence).mockResolvedValue(value);
  }
  return render(<CadenceCard />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

const reproaches = /missed|broken|lost|behind|failed|overdue|don't break/i;

afterEach(() => {
  vi.mocked(api.getCadence).mockReset();
});

describe("the cadence card", () => {
  it("counts the weeks in a row, this one included", async () => {
    renderCard(cadence());

    expect(
      await screen.findByText("3 weeks in a row, this one included."),
    ).toBeInTheDocument();
    expect(screen.getByTestId("longest-run")).toHaveTextContent("5 weeks");
    expect(screen.getByTestId("weeks-practised")).toHaveTextContent("9");
  });

  it("draws the last seven days ending today, oldest first", async () => {
    renderCard(cadence());

    const days = within(
      await screen.findByTestId("last-seven-days"),
    ).getAllByRole("listitem");
    expect(days).toHaveLength(7);
    expect(days[0]).toHaveTextContent("Thursday 15 January: no session");
    expect(days[1]).toHaveTextContent("Friday 16 January: practised");
    expect(days[5]).toHaveTextContent("Tuesday 20 January: practised");
    expect(days[6]).toHaveTextContent(
      "Wednesday 21 January, today: nothing yet",
    );
    expect(days[6]).toHaveAttribute("data-today", "true");
  });

  it("leaves this week open before anything is recorded in it", async () => {
    // A Monday morning: last week's run still stands, and nothing says the
    // candidate is late for anything.
    renderCard(
      cadence({
        active_this_week: false,
        last_seven_days: ["2026-01-16"],
        as_of: "2026-01-19",
      }),
    );

    expect(
      await screen.findByText(
        "3 weeks in a row. A session any time this week carries it on.",
      ),
    ).toBeInTheDocument();
    const today = within(screen.getByTestId("last-seven-days"))
      .getAllByRole("listitem")
      .at(-1);
    expect(today).toHaveTextContent("Monday 19 January, today: nothing yet");
  });

  it("reads a lapsed run as resting and keeps the best run", async () => {
    renderCard(
      cadence({
        run: 0,
        resting: true,
        active_this_week: false,
        last_seven_days: [],
      }),
    );

    expect(
      await screen.findByText(
        "Resting. Your longest run was 5 weeks, and it stays yours.",
      ),
    ).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(reproaches);
  });

  it("welcomes a first session rather than counting an absence", async () => {
    renderCard(
      cadence({
        run: 0,
        longest_run: 0,
        weeks_practised: 0,
        active_this_week: false,
        resting: false,
        last_practised_at: undefined,
        last_seven_days: [],
      }),
    );

    expect(
      await screen.findByText(
        "Your first session starts your weekly practice record.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByTestId("longest-run")).not.toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(reproaches);
  });

  it("says one week rather than one weeks", async () => {
    renderCard(cadence({ run: 1, longest_run: 1, weeks_practised: 1 }));

    expect(
      await screen.findByText("1 week in a row, this one included."),
    ).toBeInTheDocument();
    expect(screen.getByTestId("longest-run")).toHaveTextContent("1 week");
  });

  it("summarises the days in text for anybody not reading the cells", async () => {
    renderCard(cadence());

    expect(await screen.findByTestId("cadence-summary")).toHaveTextContent(
      "Practised on 3 of the last 7 days: Friday 16, Monday 19 and Tuesday 20 January.",
    );
  });

  it("summarises a single day without a list", async () => {
    renderCard(cadence({ last_seven_days: ["2026-01-16"] }));

    expect(await screen.findByTestId("cadence-summary")).toHaveTextContent(
      "Practised on 1 of the last 7 days: Friday 16 January.",
    );
  });

  it("names each month when the week spans two", async () => {
    renderCard(
      cadence({
        last_seven_days: ["2026-01-30", "2026-02-01"],
        as_of: "2026-02-02",
      }),
    );

    expect(await screen.findByTestId("cadence-summary")).toHaveTextContent(
      "Practised on 2 of the last 7 days: Friday 30 January and Sunday 1 February.",
    );
  });

  it("never contains a word a reproach would use", async () => {
    renderCard(cadence({ run: 1, active_this_week: false }));

    await screen.findByTestId("last-seven-days");
    expect(document.body.textContent).not.toMatch(reproaches);
  });

  it(
    "fails quietly with a retry and says nothing was lost",
    { timeout: 10_000 },
    async () => {
      const user = userEvent.setup();
      renderCard(new Error("network"));

      // The provider retries an ordinary failure twice before giving up.
      expect(
        await screen.findByText(
          "Your practice cadence could not be loaded",
          undefined,
          { timeout: 5000 },
        ),
      ).toBeInTheDocument();
      expect(screen.getByText(/stored and unchanged/)).toBeInTheDocument();
      vi.mocked(api.getCadence).mockResolvedValue(cadence());
      await user.click(screen.getByRole("button", { name: "Try again" }));
      expect(
        await screen.findByText("3 weeks in a row, this one included."),
      ).toBeInTheDocument();
    },
  );
});
