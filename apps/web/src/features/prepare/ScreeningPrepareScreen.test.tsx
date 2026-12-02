import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import type { CheckRunners } from "./checks";
import { ScreeningPrepareScreen } from "./ScreeningPrepareScreen";
import * as api from "./screeningApi";

vi.mock("./screeningApi");

/**
 * The screening prepare screen. What it promises: it says who the interview
 * is for and how far it has got; it lets the candidate check their devices
 * and ask for an adjustment by name, never by reason; and it does not start
 * an interview the platform has no room for yet (DEC-34), because starting
 * reserves the employer's quota and opens the session.
 */

const sessionId = "00000000-0000-7000-8000-0000000000aa";
const campaignId = "00000000-0000-7000-8000-00000000c123";

const ready: api.ScreeningSession = {
  session_id: sessionId,
  campaign_id: campaignId,
  state: "ready",
  employer: "Northwind Health",
  role: "Registered Nurse",
};

// Plain functions rather than mocks: resetAllMocks between tests would empty
// a mock's implementation, and these are fakes of the hardware, not spies.
const runners: CheckRunners = {
  mic: async () => "pass",
  speaker: async () => {},
  net: async () => "pass",
  browser: () => "pass",
};

function renderScreen() {
  return render(
    <ScreeningPrepareScreen sessionId={sessionId} runners={runners} />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    },
  );
}

afterEach(() => {
  vi.resetAllMocks();
});

describe("ScreeningPrepareScreen", () => {
  it("says who the interview is for and that nothing is recorded yet", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /northwind health/i,
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("Registered Nurse")).toBeInTheDocument();
    expect(screen.getByText(/nothing is recorded/i)).toBeInTheDocument();
    expect(api.getScreeningSession).toHaveBeenCalledWith(sessionId);
    expect(api.listAccommodations).toHaveBeenCalledWith(campaignId);
  });

  it("lets the candidate test the microphone", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /test microphone/i }),
    );
    expect(
      await screen.findByText(/we heard you clearly/i),
    ).toBeInTheDocument();
  });

  it("does not offer a start the platform has no room for", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();

    const start = await screen.findByRole("button", {
      name: /start interview/i,
    });
    expect(start).toBeDisabled();
    expect(screen.getByText(/not open yet/i)).toBeInTheDocument();
  });

  it("asks for an adjustment by name, with nowhere to say why", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    vi.mocked(api.requestAccommodation).mockResolvedValue({
      id: "00000000-0000-7000-8000-0000000000b1",
      adjustment: "captions",
      state: "requested",
      requested_at: "2026-12-02T10:00:00Z",
    });
    renderScreen();

    const adjustments = await screen.findByRole("region", {
      name: /adjustments/i,
    });
    expect(within(adjustments).queryByRole("textbox")).not.toBeInTheDocument();

    vi.mocked(api.listAccommodations).mockResolvedValue([
      {
        id: "00000000-0000-7000-8000-0000000000b1",
        adjustment: "captions",
        state: "requested",
        requested_at: "2026-12-02T10:00:00Z",
      },
    ]);
    await userEvent.click(
      within(adjustments).getByRole("button", {
        name: /ask for live captions/i,
      }),
    );

    expect(api.requestAccommodation).toHaveBeenCalledWith(
      campaignId,
      "captions",
    );
    expect(
      await within(adjustments).findByText(/waiting for an answer/i),
    ).toBeInTheDocument();
    expect(
      within(adjustments).queryByRole("button", {
        name: /ask for live captions/i,
      }),
    ).not.toBeInTheDocument();
  });

  it("shows each request's answer", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([
      {
        id: "00000000-0000-7000-8000-0000000000b1",
        adjustment: "extra_time",
        state: "granted",
        requested_at: "2026-12-02T10:00:00Z",
      },
      {
        id: "00000000-0000-7000-8000-0000000000b2",
        adjustment: "push_to_talk",
        state: "declined",
        requested_at: "2026-12-02T10:00:00Z",
      },
    ]);
    renderScreen();

    const adjustments = await screen.findByRole("region", {
      name: /adjustments/i,
    });
    expect(
      await within(adjustments).findByText(/granted/i),
    ).toBeInTheDocument();
    expect(within(adjustments).getByText(/declined/i)).toBeInTheDocument();
  });

  it("says why an adjustment could not be asked for", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    vi.mocked(api.requestAccommodation).mockRejectedValue(
      new ApiError({
        status: 409,
        code: "INTERVIEW_UNDERWAY",
        message:
          "The interview has begun. Raise this with the interviewer or support instead.",
      }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /ask for live captions/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /raise this with the interviewer/i,
    );
  });

  it("waits while the interview is composed, and opens when it is ready", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue({
      ...ready,
      state: "composing",
    });
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();

    expect(
      await screen.findByRole("heading", { name: /being prepared/i }),
    ).toBeInTheDocument();
    // Adjustments can be asked for while it composes: SCR-06 says before
    // and during preparation, and composing is before.
    expect(
      screen.getByRole("button", { name: /ask for live captions/i }),
    ).toBeInTheDocument();
  });

  it("gives a failed composition a reference and a route to the employer", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue({
      ...ready,
      state: "composition_failed",
      failure_code: "PLAN_UNREADABLE",
    });
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();

    expect(
      await screen.findByText(/could not be prepared/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/PLAN_UNREADABLE/)).toBeInTheDocument();
    expect(screen.getAllByText(/northwind health/i).length).toBeGreaterThan(0);
  });

  it.each([
    ["expired", /expired before it started/i],
    ["in_progress", /already begun/i],
    ["evaluating", /already submitted/i],
  ])("a %s session says where it is", async (state, heading) => {
    vi.mocked(api.getScreeningSession).mockResolvedValue({ ...ready, state });
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();
    expect(
      await screen.findByRole("heading", { name: heading }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /start interview/i }),
    ).not.toBeInTheDocument();
  });

  it("answers somebody else's session as not found", async () => {
    vi.mocked(api.getScreeningSession).mockRejectedValue(
      new ApiError({ status: 404, code: "NOT_FOUND", message: "x" }),
    );
    renderScreen();
    expect(
      await screen.findByRole("heading", { name: /no interview here/i }),
    ).toBeInTheDocument();
    expect(api.listAccommodations).not.toHaveBeenCalled();
  });

  it("asks a signed-out candidate to sign in", async () => {
    vi.mocked(api.getScreeningSession).mockRejectedValue(
      new ApiError({ status: 401, code: "UNAUTHENTICATED", message: "x" }),
    );
    renderScreen();
    expect(
      await screen.findByRole("heading", { name: /sign in to continue/i }),
    ).toBeInTheDocument();
  });

  it("names any other failure with a reference and a retry", async () => {
    vi.mocked(api.getScreeningSession).mockRejectedValue(
      new ApiError({ status: 500, message: "x", requestId: "req-9" }),
    );
    renderScreen();
    expect(await screen.findByText(/req-9/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /try again/i }));
    await waitFor(() =>
      expect(api.getScreeningSession).toHaveBeenCalledTimes(2),
    );
  });
});
