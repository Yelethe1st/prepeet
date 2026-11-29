import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import { getReadiness } from "./api";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/**
 * The dashboard's one call. Worth a test because the path is a string the
 * generated types cannot check, and a wrong one is a home screen that shows
 * an empty state for everybody rather than an error for anybody.
 */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("dashboard api", () => {
  it("reads readiness from the caller's own progression", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ roles: [] } as never);

    await expect(getReadiness()).resolves.toEqual({ roles: [] });
    expect(apiFetch).toHaveBeenCalledWith("/me/progression/readiness");
  });
});
