import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { ApiError } from "@/lib/api/client";
import * as practiceApi from "@/lib/api/practice";
import { QueryProvider } from "@/lib/api/QueryProvider";

import { PracticeHistoryPanel } from "./PracticeHistoryPanel";

vi.mock("@/lib/api/practice");

/**
 * The candidate's practice history (PRG-06's last box): stop using it, see
 * what is held, take a copy.
 *
 * The assertions are about honesty. Turning the switch off must say it
 * deletes nothing, because "stop using" and "erase" are different choices.
 * What is shown as held must be what is downloaded, from one read, so the two
 * can never disagree. And a history that failed to load must not be shown as
 * an empty one.
 */

function renderPanel(): ReturnType<typeof render> {
  return render(<PracticeHistoryPanel />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

const history: practiceApi.PracticeHistory = {
  exported_at: "2026-12-01T10:00:00Z",
  personalisation_enabled: true,
  requirements: [
    {
      id: "r-1",
      intent: "Open with a headline",
      status: "active",
      version: 2,
      criteria: [],
      created_at: "2026-11-01T10:00:00Z",
    },
  ],
  criteria_versions: [
    { requirement_id: "r-1", version: 1, criteria: [] },
    { requirement_id: "r-1", version: 2, criteria: [] },
  ],
  outcomes: [],
  self_reports: [
    {
      session_id: "s-1",
      phase: "before",
      rating: 3,
      reported_at: "2026-11-02T10:00:00Z",
    },
  ],
  observations: [
    {
      id: "o-1",
      session_id: "s-1",
      competency_id: "ownership",
      status: "assessed",
      rubric_reference: "rubric/practice-default",
      rubric_version: "1",
      observed_at: "2026-11-02T10:00:00Z",
    },
    {
      id: "o-2",
      session_id: "s-1",
      competency_id: "debugging",
      status: "assessed",
      rubric_reference: "rubric/practice-default",
      rubric_version: "1",
      observed_at: "2026-11-02T10:00:00Z",
    },
  ],
};

beforeEach(() => {
  vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue({
    personalisation_enabled: true,
    requirements: [],
  });
  vi.mocked(practiceApi.getPracticeHistory).mockResolvedValue(history);
  vi.mocked(practiceApi.setPersonalisation).mockImplementation(
    async (enabled) => enabled,
  );
});

afterEach(() => {
  vi.mocked(practiceApi.getPracticeSuggestions).mockReset();
  vi.mocked(practiceApi.getPracticeHistory).mockReset();
  vi.mocked(practiceApi.setPersonalisation).mockReset();
  vi.unstubAllGlobals();
});

/** jsdom's Blob has no text(), so read it the way a browser could. */
function textOf(blob: Blob): Promise<string> {
  return new Promise((resolve) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.readAsText(blob);
  });
}

describe("the practice history panel", () => {
  it("turns the use of history off and says nothing is deleted", async () => {
    const user = userEvent.setup();
    renderPanel();

    const stop = await screen.findByRole("button", {
      name: /stop using my history/i,
    });
    expect(screen.getByText(/nothing is deleted/i)).toBeInTheDocument();
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue({
      personalisation_enabled: false,
      requirements: [],
    });
    await user.click(stop);

    expect(practiceApi.setPersonalisation).toHaveBeenCalledWith(false);
    expect(
      await screen.findByRole("button", { name: /use my history again/i }),
    ).toBeInTheDocument();
    expect(screen.getByText(/is not being used/i)).toBeInTheDocument();
  });

  it("turns it back on", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockResolvedValue({
      personalisation_enabled: false,
      requirements: [],
    });
    const user = userEvent.setup();
    renderPanel();

    await user.click(
      await screen.findByRole("button", { name: /use my history again/i }),
    );
    expect(practiceApi.setPersonalisation).toHaveBeenCalledWith(true);
  });

  it("does not offer a switch it cannot read", async () => {
    vi.mocked(practiceApi.getPracticeSuggestions).mockRejectedValue(
      new ApiError({ status: 403, message: "no" }),
    );
    renderPanel();

    expect(
      await screen.findByText(
        /whether your history is in use could not be loaded/i,
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /stop using|use my history/i }),
    ).not.toBeInTheDocument();
  });

  it("says when the switch could not be changed", async () => {
    vi.mocked(practiceApi.setPersonalisation).mockRejectedValue(
      new ApiError({ status: 403, message: "no" }),
    );
    const user = userEvent.setup();
    renderPanel();

    await user.click(
      await screen.findByRole("button", { name: /stop using my history/i }),
    );
    expect(
      await screen.findByText(/could not be changed/i),
    ).toBeInTheDocument();
  });

  it("shows what is held only when asked, counted from the export", async () => {
    const user = userEvent.setup();
    renderPanel();

    await screen.findByRole("button", { name: /stop using my history/i });
    expect(practiceApi.getPracticeHistory).not.toHaveBeenCalled();
    await user.click(
      screen.getByRole("button", { name: /show what is held/i }),
    );

    const held = await screen.findByTestId("history-held");
    expect(held).toHaveTextContent(/1 requirement, with 2 versions/);
    expect(held).toHaveTextContent(/0 requirement results/);
    expect(held).toHaveTextContent(/1 confidence rating/);
    expect(held).toHaveTextContent(/2 competency readings/);
  });

  it("downloads exactly what it showed", async () => {
    const created: Blob[] = [];
    vi.stubGlobal("URL", {
      ...URL,
      createObjectURL: (blob: Blob) => {
        created.push(blob);
        return "blob:history";
      },
      revokeObjectURL: vi.fn(),
    });
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    const user = userEvent.setup();
    renderPanel();

    await user.click(
      await screen.findByRole("button", { name: /show what is held/i }),
    );
    await user.click(
      await screen.findByRole("button", { name: /download a copy/i }),
    );

    expect(practiceApi.getPracticeHistory).toHaveBeenCalledTimes(1);
    expect(click).toHaveBeenCalled();
    expect(JSON.parse(await textOf(created[0]!))).toEqual(history);
    click.mockRestore();
  });

  it("names how to erase, rather than implying the switch does it", async () => {
    renderPanel();

    expect(
      await screen.findByText(/erase it on its card above/i),
    ).toBeInTheDocument();
  });

  it("says the history failed to load rather than that it is empty", async () => {
    vi.mocked(practiceApi.getPracticeHistory).mockRejectedValue(
      new ApiError({ status: 403, message: "no" }),
    );
    const user = userEvent.setup();
    renderPanel();

    await user.click(
      await screen.findByRole("button", { name: /show what is held/i }),
    );
    expect(await screen.findByText(/could not be loaded/i)).toBeInTheDocument();
    expect(screen.queryByTestId("history-held")).not.toBeInTheDocument();
  });

  it("hides what is held again", async () => {
    const user = userEvent.setup();
    renderPanel();

    await user.click(
      await screen.findByRole("button", { name: /show what is held/i }),
    );
    await screen.findByTestId("history-held");
    await user.click(
      screen.getByRole("button", { name: /hide what is held/i }),
    );
    await waitFor(() =>
      expect(screen.queryByTestId("history-held")).not.toBeInTheDocument(),
    );
  });

  it("has no detectable accessibility violations", async () => {
    const user = userEvent.setup();
    const { container } = renderPanel();
    await user.click(
      await screen.findByRole("button", { name: /show what is held/i }),
    );
    await within(container).findByTestId("history-held");

    expect(await axe(container)).toHaveNoViolations();
  });
});
