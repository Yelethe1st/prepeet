import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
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
      quiet_hours: {
        start_minute: 60,
        end_minute: 300,
        time_zone: "Europe/London",
      },
    });

    expect(await screen.findByTestId("quiet-from")).toHaveValue("01:00");
    expect(screen.getByTestId("quiet-until")).toHaveValue("05:00");
    expect(screen.getByTestId("quiet-zone")).toHaveValue("Europe/London");
  });

  it("saves the hours somebody actually typed", async () => {
    renderSection({
      ...profile,
      quiet_hours: { start_minute: 22 * 60, end_minute: 7 * 60 },
    });

    // fireEvent rather than typing: a time input in jsdom takes a whole
    // value, and what is under test is the conversion rather than the
    // browser's own editing.
    fireEvent.change(await screen.findByTestId("quiet-from"), {
      target: { value: "23:30" },
    });
    fireEvent.change(screen.getByTestId("quiet-until"), {
      target: { value: "06:15" },
    });
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    await waitFor(() =>
      expect(vi.mocked(api.saveProfile)).toHaveBeenCalledWith(
        expect.objectContaining({
          quiet_hours: expect.objectContaining({
            start_minute: 23 * 60 + 30,
            end_minute: 6 * 60 + 15,
          }),
        }),
      ),
    );
  });

  it("suggests UTC when the browser will not say where it is", async () => {
    // A locked-down browser throws rather than answering. The suggestion
    // falls back rather than the section failing to render.
    const resolved = vi.spyOn(Intl, "DateTimeFormat").mockImplementation(() => {
      throw new Error("no zone available");
    });
    try {
      renderSection();
      await userEvent.click(await screen.findByTestId("quiet-hours-on"));
      expect(screen.getByTestId("quiet-zone")).toHaveAttribute(
        "placeholder",
        "UTC",
      );
    } finally {
      resolved.mockRestore();
    }
  });

  it("saves the product-updates answer and a typed zone", async () => {
    renderSection();

    await userEvent.click(await screen.findByTestId("notify-updates"));
    await userEvent.click(screen.getByTestId("quiet-hours-on"));
    fireEvent.change(screen.getByTestId("quiet-zone"), {
      target: { value: "Pacific/Auckland" },
    });
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    await waitFor(() =>
      expect(vi.mocked(api.saveProfile)).toHaveBeenCalledWith(
        expect.objectContaining({
          notify_product_updates: true,
          quiet_hours: expect.objectContaining({
            time_zone: "Pacific/Auckland",
          }),
        }),
      ),
    );
  });

  it("turning quiet hours off removes the window rather than zeroing it", async () => {
    // A window of zero length is a window somebody set to nothing, which
    // the server reads differently from having none at all.
    renderSection({
      ...profile,
      quiet_hours: { start_minute: 22 * 60, end_minute: 7 * 60 },
    });

    await userEvent.click(await screen.findByTestId("quiet-hours-on"));
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    await waitFor(() =>
      expect(vi.mocked(api.saveProfile)).toHaveBeenCalledWith(
        expect.objectContaining({ quiet_hours: undefined }),
      ),
    );
    expect(screen.queryByTestId("quiet-from")).toBeNull();
  });

  it("says the preferences are unchanged when they cannot be loaded", async () => {
    vi.mocked(api.getProfile).mockRejectedValue(new Error("offline"));
    render(<NotificationSection />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    expect(
      await screen.findByText(/stored and unchanged/i, undefined, {
        timeout: 5000,
      }),
    ).toBeInTheDocument();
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
  it("says which part of the quiet hours was refused, beside the zone", async () => {
    // The zone is typed by hand, so a misspelt city is the ordinary way to
    // be refused. "Nothing was changed" alone left the person guessing
    // which of the settings they had just changed was the problem.
    vi.mocked(api.getProfile).mockResolvedValue(profile);
    vi.mocked(api.saveProfile).mockRejectedValue(
      new ApiError({
        status: 400,
        code: "VALIDATION_FAILED",
        message: "The request was not valid.",
        fieldErrors: {
          "quiet_hours.time_zone":
            "candidate: TIME_ZONE_UNKNOWN: that is not a time zone this system knows",
        },
      }),
    );
    render(<NotificationSection />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    await userEvent.click(await screen.findByTestId("quiet-hours-on"));
    fireEvent.change(screen.getByTestId("quiet-zone"), {
      target: { value: "Europe/Londn" },
    });
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    const failed = await screen.findByTestId("save-failed");
    expect(failed).toHaveTextContent(/time zone/i);
    expect(failed).toHaveTextContent(/Europe\/London/);
    // The server's internal wording never reaches the person.
    expect(failed).not.toHaveTextContent(/TIME_ZONE_UNKNOWN/);
    expect(screen.getByTestId("quiet-zone")).toHaveAttribute(
      "aria-invalid",
      "true",
    );
  });
  it.each([
    ["quiet_hours", /start and an end/i],
    // A field this screen does not own says only that nothing changed.
    ["disciplines", /nothing was changed/i],
  ])("words a refusal of %s for this screen", async (field, words) => {
    vi.mocked(api.getProfile).mockResolvedValue(profile);
    vi.mocked(api.saveProfile).mockRejectedValue(
      new ApiError({
        status: 400,
        message: "The request was not valid.",
        fieldErrors: { [field]: "candidate: SOMETHING: internal words" },
      }),
    );
    render(<NotificationSection />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    await userEvent.click(await screen.findByTestId("notify-reminders"));
    await userEvent.click(screen.getByRole("button", { name: /save/i }));

    const failed = await screen.findByTestId("save-failed");
    expect(failed).toHaveTextContent(words);
    expect(failed).not.toHaveTextContent(/internal words/);
  });
});
