import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import { getConfidence, rateConfidence } from "./api";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/** The address and the verb: a wrong one is a defect no screen test sees. */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the confidence calls", () => {
  it("reads one session's ratings", async () => {
    const ratings = { before: { rating: 2, reported_at: "x" } };
    vi.mocked(apiFetch).mockResolvedValue(ratings as never);

    await expect(getConfidence("s-1")).resolves.toBe(ratings);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith(
      "/interviews/s-1/confidence",
    );
  });

  it("puts one phase's rating", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);

    await rateConfidence("s-1", "after", 4);
    expect(vi.mocked(apiFetch)).toHaveBeenCalledWith(
      "/interviews/s-1/confidence/after",
      { method: "PUT", body: { rating: 4 } },
    );
  });
});
