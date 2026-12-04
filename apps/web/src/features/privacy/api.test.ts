import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import {
  downloadDataExport,
  fileDataRequest,
  listDataRequests,
  listImprovementConsents,
  withdrawImprovementConsent,
} from "./api";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/** The data-request calls: the person is the session, never the body. */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the data-request calls", () => {
  it("lists the caller's requests and unwraps them", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ requests: [] } as never);
    expect(await listDataRequests()).toEqual([]);
    expect(apiFetch).toHaveBeenCalledWith("/me/data-requests");
  });

  it("files a request with only what the person said", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await fileDataRequest({ kind: "correction", detail: "Surname is Okafor." });
    expect(apiFetch).toHaveBeenCalledWith("/me/data-requests", {
      method: "POST",
      body: { kind: "correction", detail: "Surname is Okafor." },
    });
  });

  it("downloads one request's copy", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);
    await downloadDataExport("req-1");
    expect(apiFetch).toHaveBeenCalledWith("/me/data-requests/req-1/export");
  });
});

describe("the improvement consent calls", () => {
  it("lists the caller's consents", async () => {
    vi.mocked(apiFetch).mockResolvedValue({ consents: [] } as never);

    expect(await listImprovementConsents()).toEqual([]);
    expect(apiFetch).toHaveBeenCalledWith("/me/improvement-consents");
  });

  it("withdraws one session's consent", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);

    await withdrawImprovementConsent("ses-1");

    expect(apiFetch).toHaveBeenCalledWith(
      "/me/improvement-consents/ses-1/withdraw",
      { method: "POST" },
    );
  });
});
