import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import { SessionsScreen } from "./SessionsScreen";
import { MACHINE_STATES, STATE_ROWS } from "./states";
import * as api from "@/lib/api/sessions";
import type { InterviewSession } from "@/lib/api/sessions";

const replace = vi.fn();
let search = "";
vi.mock("next/navigation", () => ({
  useRouter: () => ({ replace, push: replace }),
  useSearchParams: () => new URLSearchParams(search),
  usePathname: () => "/practice",
}));

vi.mock("@/lib/api/sessions");

/**
 * SES-07 from the outside: every state the machine can reach renders with
 * the one action that applies to it - the completeness the prototype gap
 * was about - and the filter lives in the URL, so a refresh keeps it.
 */

function sessionIn(state: string, id: string): InterviewSession {
  return {
    id,
    mode: "practice",
    state,
    config: {
      discipline: "software-engineering",
      role: "rl_swe",
      shape: "shape_technical",
      minutes: 40,
      persona: "per_ama",
    },
    recording_preference: "audio_and_transcript",
    consent_version: "1.0.0",
    created_at: "2026-08-27T10:00:00Z",
  };
}

function renderSessions(sessions: InterviewSession[]) {
  vi.mocked(api.listSessions).mockResolvedValue(sessions);
  return render(<SessionsScreen />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(api.listSessions).mockReset();
  replace.mockReset();
  search = "";
});

describe("completeness", () => {
  it("every lifecycle state the machine can reach renders with its own action", async () => {
    const sessions = MACHINE_STATES.map((state, index) =>
      sessionIn(
        state,
        `00000000-0000-7000-8000-0000000000${index.toString(16).padStart(2, "0")}`,
      ),
    );
    renderSessions(sessions);

    await screen.findByText(STATE_ROWS.review_ready.label);
    for (const state of MACHINE_STATES) {
      const spec = STATE_ROWS[state];
      const row = screen.getByTestId(`session-${state}`);
      expect(within(row).getByText(spec.label)).toBeInTheDocument();
      const action = within(row).getByRole("link", { name: spec.action });
      expect(action).toHaveAttribute(
        "href",
        spec.href(row.dataset.sessionId ?? ""),
      );
    }
  });
});

describe("filters", () => {
  it("reads the filter from the URL, so a refresh keeps it", async () => {
    search = "filter=attention";
    renderSessions([
      sessionIn("review_ready", "00000000-0000-7000-8000-0000000000a1"),
      sessionIn("evaluation_failed", "00000000-0000-7000-8000-0000000000a2"),
    ]);

    await screen.findByText(STATE_ROWS.evaluation_failed.label);
    expect(
      screen.queryByText(STATE_ROWS.review_ready.label),
    ).not.toBeInTheDocument();
  });

  it("choosing a filter writes it to the URL", async () => {
    renderSessions([
      sessionIn("review_ready", "00000000-0000-7000-8000-0000000000a1"),
    ]);
    const user = userEvent.setup();

    await screen.findByText(STATE_ROWS.review_ready.label);
    await user.click(screen.getByRole("tab", { name: /needs attention/i }));

    expect(replace).toHaveBeenCalledWith("/practice?filter=attention", {
      scroll: false,
    });
  });
});

describe("the empty history", () => {
  it("offers the wizard rather than a blank table", async () => {
    renderSessions([]);

    expect(
      await screen.findByText(/no practice sessions yet/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /start a practice interview/i }),
    ).toHaveAttribute("href", "/practice/new");
  });
});

describe("the states around the list", () => {
  it("a filter that matches nothing says so and keeps All available", async () => {
    search = "filter=attention";
    renderSessions([
      sessionIn("review_ready", "00000000-0000-7000-8000-0000000000a1"),
    ]);

    expect(
      await screen.findByText(/nothing under this filter/i),
    ).toHaveTextContent(/still exists under All/i);
  });

  it("choosing All clears the filter from the URL rather than naming it", async () => {
    search = "filter=finished";
    renderSessions([
      sessionIn("review_ready", "00000000-0000-7000-8000-0000000000a1"),
    ]);
    const user = userEvent.setup();

    await user.click(await screen.findByRole("tab", { name: /^all$/i }));

    expect(replace).toHaveBeenCalledWith("/practice", { scroll: false });
  });

  it("a state the machine gains later renders as itself with the safest action", async () => {
    renderSessions([
      sessionIn("quarantined", "00000000-0000-7000-8000-0000000000a3"),
    ]);

    const row = await screen.findByTestId("session-quarantined");
    expect(within(row).getByText("quarantined")).toBeInTheDocument();
    expect(
      within(row).getByRole("link", { name: /see status/i }),
    ).toHaveAttribute(
      "href",
      "/session/00000000-0000-7000-8000-0000000000a3/complete",
    );
  });

  it("a failure names what is safe and offers a retry", async () => {
    vi.mocked(api.listSessions).mockRejectedValue(
      new ApiError({ status: 500, message: "boom", requestId: "req_31" }),
    );
    render(<SessionsScreen />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/req_31/);
    expect(alert).toHaveTextContent(/unaffected/i);
  });

  it("a failure code is shown beside the state that carries one", async () => {
    const failed = {
      ...sessionIn(
        "composition_failed",
        "00000000-0000-7000-8000-0000000000a4",
      ),
      failure_code: "FAILURE_CODE_ARTIFACT_NOT_FOUND",
    };
    renderSessions([failed]);

    const row = await screen.findByTestId("session-composition_failed");
    expect(
      within(row).getByText("FAILURE_CODE_ARTIFACT_NOT_FOUND"),
    ).toBeInTheDocument();
  });
});

describe("deleting one session and keeping your progress", () => {
  afterEach(() => {
    vi.mocked(api.deleteSession).mockReset();
  });

  it("explains exactly what goes and what stays before anything is deleted", async () => {
    renderSessions([sessionIn("review_ready", "ses-1")]);
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );

    const confirm = within(row).getByRole("group", {
      name: /delete this session/i,
    });
    expect(confirm).toHaveTextContent(/transcript, recording and evaluation/i);
    expect(confirm).toHaveTextContent(/your goals stay/i);
    expect(confirm).toHaveTextContent(/recalculated from your other sessions/i);
    expect(confirm).toHaveTextContent(/cannot be undone/i);
    expect(
      within(confirm).getByRole("link", { name: /download your data first/i }),
    ).toHaveAttribute("href", "/privacy/requests");
    expect(api.deleteSession).not.toHaveBeenCalled();
  });

  it("deletes on confirmation and says the progress was recalculated", async () => {
    vi.mocked(api.deleteSession).mockResolvedValue({
      session_ids: ["ses-1"],
      removed: [{ area: "sessions", count: 1 }],
    });
    renderSessions([sessionIn("review_ready", "ses-1")]);
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );
    vi.mocked(api.listSessions).mockResolvedValue([]);
    await userEvent.click(
      within(row).getByRole("button", { name: /yes, delete it/i }),
    );

    expect(api.deleteSession).toHaveBeenCalledWith("ses-1");
    expect(await screen.findByText(/session deleted/i)).toBeInTheDocument();
    expect(
      screen.getByText(/recalculated from your other sessions/i),
    ).toBeInTheDocument();
  });

  it("lets the person step back", async () => {
    renderSessions([sessionIn("review_ready", "ses-1")]);
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );
    await userEvent.click(
      within(row).getByRole("button", { name: /keep it/i }),
    );
    expect(
      within(row).queryByRole("group", { name: /delete this session/i }),
    ).not.toBeInTheDocument();
    expect(api.deleteSession).not.toHaveBeenCalled();
  });

  it("offers no delete on a session something is still working on", async () => {
    renderSessions([
      sessionIn("in_progress", "ses-2"),
      sessionIn("evaluating", "ses-3"),
    ]);
    for (const state of ["in_progress", "evaluating"]) {
      const row = await screen.findByTestId(`session-${state}`);
      expect(
        within(row).queryByRole("button", { name: /delete this session/i }),
      ).not.toBeInTheDocument();
    }
  });

  it("hands an old sign-in to the step-up prompt, then deletes once proved", async () => {
    vi.mocked(api.deleteSession)
      .mockRejectedValueOnce(
        new ApiError({ status: 403, code: "STEP_UP_REQUIRED", message: "x" }),
      )
      .mockResolvedValueOnce({ session_ids: ["ses-1"], removed: [] });
    vi.mocked(api.listSessions).mockResolvedValue([
      sessionIn("review_ready", "ses-1"),
    ]);
    render(
      <SessionsScreen
        renderStepUp={({ onConfirmed }) => (
          <button type="button" onClick={onConfirmed}>
            Prove it
          </button>
        )}
      />,
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <QueryProvider>{children}</QueryProvider>
        ),
      },
    );
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );
    await userEvent.click(
      within(row).getByRole("button", { name: /yes, delete it/i }),
    );
    vi.mocked(api.listSessions).mockResolvedValue([]);
    await userEvent.click(
      await within(row).findByRole("button", { name: /prove it/i }),
    );

    // The deletion the person asked for goes ahead once they have proved it
    // is them: they are not sent away to sign in and start again.
    await waitFor(() => expect(api.deleteSession).toHaveBeenCalledTimes(2));
    expect(await screen.findByText(/session deleted/i)).toBeInTheDocument();
  });

  it("without a prompt to hand to, says to sign in again", async () => {
    vi.mocked(api.deleteSession).mockRejectedValue(
      new ApiError({ status: 403, code: "STEP_UP_REQUIRED", message: "x" }),
    );
    renderSessions([sessionIn("review_ready", "ses-1")]);
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );
    await userEvent.click(
      within(row).getByRole("button", { name: /yes, delete it/i }),
    );
    const alert = await within(row).findByRole("alert");
    expect(
      within(alert).getByRole("link", { name: /sign in again/i }),
    ).toHaveAttribute("href", "/login");
  });

  it("says, in the server's words, why a deletion could not happen", async () => {
    vi.mocked(api.deleteSession).mockRejectedValue(
      new ApiError({
        status: 409,
        code: "SESSION_BUSY",
        message:
          "This session is still being worked on. Try again once it has finished.",
      }),
    );
    renderSessions([sessionIn("review_ready", "ses-1")]);
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );
    await userEvent.click(
      within(row).getByRole("button", { name: /yes, delete it/i }),
    );
    expect(await within(row).findByRole("alert")).toHaveTextContent(
      /still being worked on/i,
    );
  });
});
