import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";

import { NotificationSection } from "./NotificationSection";
import * as api from "./api";
import type { CandidateProfile } from "./api";

vi.mock("./api");

/**
 * PRC-05's preferences, from the outside.
 *
 * The two failures worth guarding: a screen that folds "tell me my
 * results are ready" into "remind me to practise", which takes away an
 * answer people actually give differently; and a quiet-hours control that
 * reads as dropping messages, which would make somebody set a window and
 * then wonder where their results went.
 */

const profile: CandidateProfile = {
  disciplines: [],
  target_roles: [],
  extended_time: false,
  captions: false,
  reduced_motion: false,
  notify_product_updates: false,
  notify_practice_reminders: true,
  notify_results: true,
};

function renderSection(value: CandidateProfile = profile) {
  vi.mocked(api.getProfile).mockResolvedValue(value);
  vi.mocked(api.saveProfile).mockResolvedValue(value);
  return render(<NotificationSection />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(api.getProfile).mockReset();
  vi.mocked(api.saveProfile).mockReset();
});

describe("NotificationSection", () => {
  it("asks about results separately from reminders", async () => {
    renderSection();

    expect(await screen.findByTestId("notify-results")).toBeChecked();
    expect(screen.getByTestId("notify-reminders")).toBeInTheDocument();
    // Two answers, not one: plenty of people want to be told an outcome
    // they are waiting for and not to be nudged.
    expect(screen.getByTestId("notify-results")).not.toBe(
      screen.getByTestId("notify-reminders"),
    );
  });

  it("saves turning results notifications off", async () => {
    renderSection();

    await userEvent.click(await screen.findByTestId("notify-results"));
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    await waitFor(() =>
      expect(vi.mocked(api.saveProfile)).toHaveBeenCalledWith(
        expect.objectContaining({ notify_results: false }),
      ),
    );
  });

  it("says a quiet hour defers a message rather than losing it", async () => {
    renderSection();

    await screen.findByTestId("quiet-hours-on");
    expect(screen.getByText(/nothing is dropped/i)).toBeInTheDocument();
  });

  it("offers a window that wraps midnight by default, in minutes the server understands", async () => {
    renderSection();

    await userEvent.click(await screen.findByTestId("quiet-hours-on"));
    expect(screen.getByTestId("quiet-from")).toHaveValue("22:00");
    expect(screen.getByTestId("quiet-until")).toHaveValue("07:00");

    await userEvent.click(screen.getByRole("button", { name: /save/i }));
    await waitFor(() =>
      expect(vi.mocked(api.saveProfile)).toHaveBeenCalledWith(
        expect.objectContaining({
          quiet_hours: expect.objectContaining({
            start_minute: 1320,
            end_minute: 420,
          }),
        }),
      ),
    );
  });

  it("suggests a zone rather than filling one in", async () => {
    renderSection();

    await userEvent.click(await screen.findByTestId("quiet-hours-on"));
    const zone = screen.getByTestId("quiet-zone");
    // A zone we guessed and saved would be a setting nobody made, quietly
    // deciding when they are asleep.
    expect(zone).toHaveValue("");
    expect(zone).toHaveAttribute("placeholder");
  });

  it("keeps an existing window rather than replacing it", async () => {
    renderSection({
      ...profile,
      quiet_hours: { start_minute: 60, end_minute: 300, time_zone: "Europe/London" },
    });

    expect(await screen.findByTestId("quiet-from")).toHaveValue("01:00");
    expect(screen.getByTestId("quiet-until")).toHaveValue("05:00");
    expect(screen.getByTestId("quiet-zone")).toHaveValue("Europe/London");
  });

  it("says nothing was changed when a save fails", async () => {
    vi.mocked(api.getProfile).mockResolvedValue(profile);
    vi.mocked(api.saveProfile).mockRejectedValue(new Error("offline"));
    render(<NotificationSection />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    await userEvent.click(await screen.findByTestId("notify-reminders"));
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    expect(await screen.findByTestId("save-failed")).toHaveTextContent(
      /nothing was changed/i,
    );
  });
});
