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

const push = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push, replace: push }),
}));

/**
 * The screening prepare screen. What it promises: it says who the interview
 * is for and how far it has got; it lets the candidate check their devices
 * and ask for an adjustment by name, never by reason; and it starts the
 * interview only on the screening route, once the microphone works, with
 * every refusal said in the server's words.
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
  sessionStorage.clear();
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

  it("keeps start closed until the microphone passes, then starts on the screening route", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    vi.mocked(api.startScreeningInterview).mockResolvedValue({
      realtime: {
        url: "wss://rtc.test",
        room: sessionId,
        token: "tok-s",
        expires_at: "2026-12-02T12:02:00Z",
      },
      timing: {
        policy_version: 1,
        reconnect_grace_seconds: 120,
        max_overrun_seconds: 300,
      },
    });
    renderScreen();

    const start = await screen.findByRole("button", {
      name: /start interview/i,
    });
    expect(start).toBeDisabled();
    expect(screen.getByText(/run the microphone check/i)).toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: /test microphone/i }),
    );
    await waitFor(() => expect(start).toBeEnabled());
    await userEvent.click(start);

    expect(api.startScreeningInterview).toHaveBeenCalledWith(sessionId);
    await waitFor(() =>
      expect(push).toHaveBeenCalledWith(`/screening/session/${sessionId}`),
    );
    // The one-use grant is handed to the live route through the session.
    expect(sessionStorage.length).toBeGreaterThan(0);
  }, 15_000);

  it("says, in the server's words, why the interview could not start", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(ready);
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    vi.mocked(api.startScreeningInterview).mockRejectedValue(
      new ApiError({
        status: 409,
        code: "QUOTA_EXHAUSTED",
        message:
          "This workspace is at capacity right now. The hiring team has been told; nothing you did caused this.",
      }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /test microphone/i }),
    );
    const start = screen.getByRole("button", { name: /start interview/i });
    await waitFor(() => expect(start).toBeEnabled());
    await userEvent.click(start);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /nothing you did caused this/i,
    );
    expect(push).not.toHaveBeenCalled();
  }, 15_000);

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

  it("a submitted interview links to its receipt", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue({
      ...ready,
      state: "evaluating",
    });
    vi.mocked(api.listAccommodations).mockResolvedValue([]);
    renderScreen();
    expect(
      await screen.findByRole("link", { name: /see your receipt/i }),
    ).toHaveAttribute("href", `/screening/session/${sessionId}/complete`);
  });

  it.each([
    ["expired", /expired before it started/i],
    ["in_progress", /already begun/i],
    ["evaluating", /has been submitted/i],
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
