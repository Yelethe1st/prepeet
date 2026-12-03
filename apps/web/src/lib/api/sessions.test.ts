import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import { deleteSession, listSessions } from "./sessions";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/** The history read, unwrapped from its envelope. */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("listSessions", () => {
  it("asks for the caller's own sessions and unwraps the envelope", async () => {
    const sessions = [{ id: "ses-7" }, { id: "ses-8" }];
    vi.mocked(apiFetch).mockResolvedValue({ sessions } as never);

    const answered = await listSessions();

    expect(apiFetch).toHaveBeenCalledWith("/me/sessions");
    expect(answered).toBe(sessions);
  });

  it("deletes one practice session by its id", async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      session_ids: [],
      removed: [],
    } as never);
    await deleteSession("ses-1");
    expect(apiFetch).toHaveBeenLastCalledWith("/interviews/ses-1", {
      method: "DELETE",
    });
  });
});
