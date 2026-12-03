import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";
import * as sessions from "@/lib/api/sessions";
import * as auth from "@/lib/auth/api";

import { SessionHistory } from "./SessionHistory";

vi.mock("@/lib/api/sessions");
vi.mock("@/lib/auth/api");
vi.mock("next/navigation", () => ({
  useRouter: () => ({ replace: vi.fn(), push: vi.fn() }),
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => "/practice",
}));

/**
 * The composition, end to end: deleting a session with an old sign-in asks
 * the person to confirm it is them by an emailed code, and the deletion they
 * asked for then goes ahead, without signing them out.
 */
describe("SessionHistory", () => {
  it("confirms by code and then deletes", async () => {
    vi.mocked(sessions.listSessions).mockResolvedValue([
      {
        id: "ses-1",
        mode: "practice",
        state: "review_ready",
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
      },
    ]);
    vi.mocked(sessions.deleteSession)
      .mockRejectedValueOnce(
        new ApiError({ status: 403, code: "STEP_UP_REQUIRED", message: "x" }),
      )
      .mockResolvedValueOnce({ session_ids: ["ses-1"], removed: [] });
    vi.mocked(auth.requestReauthenticationCode).mockResolvedValue();
    vi.mocked(auth.reauthenticate).mockResolvedValue({} as never);

    render(<SessionHistory />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });
    const row = await screen.findByTestId("session-review_ready");
    await userEvent.click(
      within(row).getByRole("button", { name: /delete this session/i }),
    );
    await userEvent.click(
      within(row).getByRole("button", { name: /yes, delete it/i }),
    );
    const confirm = await within(row).findByRole("group", {
      name: /confirm it's you/i,
    });
    await userEvent.click(
      within(confirm).getByRole("button", { name: /email me a code/i }),
    );
    await userEvent.type(
      await within(confirm).findByRole("textbox", { name: /6-digit code/i }),
      "123456",
    );
    vi.mocked(sessions.listSessions).mockResolvedValue([]);
    await userEvent.click(
      within(confirm).getByRole("button", { name: /^confirm$/i }),
    );

    await waitFor(() =>
      expect(sessions.deleteSession).toHaveBeenCalledTimes(2),
    );
    expect(auth.reauthenticate).toHaveBeenCalledWith({ code: "123456" });
    expect(await screen.findByText(/session deleted/i)).toBeInTheDocument();
  });
});
