import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "./client";
import { getRecording } from "./recording";

vi.mock("./client", () => ({ apiFetch: vi.fn() }));

/**
 * The recording read. The address is the whole of it, and getting it wrong
 * is a defect no screen test catches because every screen test mocks this.
 */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the recording read", () => {
  it("asks for the session's own recording", async () => {
    const recording = { session_id: "ses-1", status: "available" };
    vi.mocked(apiFetch).mockResolvedValue(recording as never);

    await expect(getRecording("ses-1")).resolves.toBe(recording);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith(
      "/interviews/ses-1/recording",
    );
  });
});
