import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import {
  getScreeningSession,
  startScreeningInterview,
  listAccommodations,
  requestAccommodation,
} from "./screeningApi";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/** The screening prepare screen's calls. */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the screening prepare calls", () => {
  it("reads the candidate's own screening session", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await getScreeningSession("ses-1");
    expect(apiFetch).toHaveBeenCalledWith("/screening/sessions/ses-1");
  });

  it("starts on the screening route, never the practice one", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await startScreeningInterview("ses-1");
    expect(apiFetch).toHaveBeenCalledWith("/screening/sessions/ses-1/start", {
      method: "POST",
    });
  });

  it("lists the campaign's accommodation requests and unwraps them", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ accommodations: [] } as never);
    expect(await listAccommodations("cmp 1")).toEqual([]);
    expect(apiFetch).toHaveBeenCalledWith(
      "/screening/accommodations?campaignId=cmp%201",
    );
  });

  it("requests a named adjustment and nothing else", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await requestAccommodation("cmp-1", "captions");
    expect(apiFetch).toHaveBeenCalledWith("/screening/accommodations", {
      method: "POST",
      body: { campaign_id: "cmp-1", adjustment: "captions" },
    });
  });
});
