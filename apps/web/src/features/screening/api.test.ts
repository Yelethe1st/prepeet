import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import {
  acceptInvitation,
  declineInvitation,
  fetchDisclosure,
  fetchScreeningResult,
  getScreeningSession,
  resolveInvitation,
  startScreening,
} from "./api";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/** The screening candidate's calls: the token in a body, never in a path. */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the screening candidate's calls", () => {
  it("sends the token in the body for resolve, accept and decline", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);

    await resolveInvitation("tok");
    expect(apiFetch).toHaveBeenLastCalledWith("/screening/invitation/resolve", {
      method: "POST",
      body: { token: "tok" },
    });
    await acceptInvitation("tok");
    expect(apiFetch).toHaveBeenLastCalledWith("/screening/invitation/accept", {
      method: "POST",
      body: { token: "tok" },
    });
    await declineInvitation("tok");
    expect(apiFetch).toHaveBeenLastCalledWith("/screening/invitation/decline", {
      method: "POST",
      body: { token: "tok" },
    });
  });

  it("reads the disclosure for one campaign, encoded", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await fetchDisclosure("cmp 1");
    expect(apiFetch).toHaveBeenCalledWith(
      "/screening/disclosure?campaignId=cmp%201",
    );
  });

  it("starts with the version and digest the candidate was shown", async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      session_id: "ses-1",
      state: "composing",
    } as never);
    const started = await startScreening({
      campaign_id: "cmp-1",
      disclosure_version: "1.0.0",
      disclosure_digest: "sha256:x",
      consents: [{ purpose: "interview", granted: true }],
    });
    expect(apiFetch).toHaveBeenCalledWith("/screening/sessions", {
      method: "POST",
      body: {
        campaign_id: "cmp-1",
        disclosure_version: "1.0.0",
        disclosure_digest: "sha256:x",
        consents: [{ purpose: "interview", granted: true }],
      },
    });
    expect(started.session_id).toBe("ses-1");
  });

  it("reads the session and its permitted result on the screening routes", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await getScreeningSession("ses-1");
    expect(apiFetch).toHaveBeenLastCalledWith("/screening/sessions/ses-1");
    await fetchScreeningResult("ses-1");
    expect(apiFetch).toHaveBeenLastCalledWith(
      "/screening/sessions/ses-1/result",
    );
  });
});
