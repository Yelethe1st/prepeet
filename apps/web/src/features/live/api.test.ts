import { afterEach, describe, expect, it, vi } from "vitest";

import { apiFetch } from "@/lib/api/client";

import {
  completeInterview,
  completeScreening,
  getInterview,
  getScreeningLive,
  replayScreeningEvents,
  resumeInterview,
  resumeScreening,
  sendEvents,
  sendScreeningEvents,
} from "./api";

vi.mock("@/lib/api/client", () => ({ apiFetch: vi.fn() }));

/** The live shell's exit: read the cursor, seal at it. */

afterEach(() => {
  vi.mocked(apiFetch).mockReset();
});

describe("the live shell's exit", () => {
  it("reads the session and seals at the cursor it carries", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);

    await getInterview("ses-6");
    await completeInterview("ses-6", 1, 4);

    expect(vi.mocked(apiFetch).mock.calls[0]?.[0]).toBe("/interviews/ses-6");
    expect(apiFetch).toHaveBeenLastCalledWith("/interviews/ses-6/complete", {
      method: "POST",
      body: { connection_epoch: 1, final_sequence: 4 },
    });
  });

  it("resumes with a bodyless post to the resume route", async () => {
    vi.mocked(apiFetch).mockResolvedValue({} as never);

    await resumeInterview("ses-6");

    expect(apiFetch).toHaveBeenCalledWith("/interviews/ses-6/resume", {
      method: "POST",
    });
  });

  it("sends a control batch in the contract's envelope and narrows the answer", async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      connection_epoch: 2,
      accepted_sequence: 3,
      missing: [],
      outcomes: [{ event_id: "evt-1", status: "accepted" }],
    } as never);

    const events = [
      {
        event_id: "evt-1",
        sequence: 1,
        type: "connection.established",
        occurred_at: "2026-09-04T12:00:00.000Z",
      },
    ];
    const ack = await sendEvents("ses-6", 2, events);

    expect(apiFetch).toHaveBeenLastCalledWith("/interviews/ses-6/events", {
      method: "POST",
      body: { connection_epoch: 2, events },
    });
    // Exactly what the timeline settles against: the cursor and the
    // outcomes, nothing else to drift on.
    expect(ack).toEqual({
      accepted_sequence: 3,
      outcomes: [{ event_id: "evt-1", status: "accepted" }],
    });
  });
});

describe("replay and context", () => {
  it("replays from the cursor it was given and returns only the events", async () => {
    // A reconnect resumes after what the browser already holds; asking from
    // the start would replay answers the candidate has already seen accepted.
    const { replayEvents } = await import("./api");
    vi.mocked(apiFetch).mockResolvedValue({
      events: [{ event_id: "evt-9" }],
    } as never);

    const events = await replayEvents("ses-6", 2, 14);

    expect(apiFetch).toHaveBeenCalledWith(
      "/interviews/ses-6/events?after_epoch=2&after_sequence=14",
    );
    expect(events).toEqual([{ event_id: "evt-9" }]);
  });

  it("resolves the live surface's names from all three catalogues", async () => {
    const { fetchLiveContext } = await import("./api");
    vi.mocked(apiFetch).mockImplementation(async (path: string) => {
      if (path === "/catalog/personas") return { personas: ["p"] } as never;
      if (path === "/catalog/roles") return { roles: ["r"] } as never;
      return { shapes: ["s"] } as never;
    });

    const context = await fetchLiveContext();

    expect(
      vi
        .mocked(apiFetch)
        .mock.calls.map((call) => call[0])
        .sort(),
    ).toEqual([
      "/catalog/interview-shapes",
      "/catalog/personas",
      "/catalog/roles",
    ]);
    expect(context).toEqual({ personas: ["p"], roles: ["r"], shapes: ["s"] });
  });
});

describe("the screening live room's calls", () => {
  // Every one on a screening route: the practice routes refuse a screening
  // session (IAM-06), so a call that drifted onto one would fail live.
  it("reads, resumes, sends, replays and completes on the screening routes", async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      accepted_sequence: 3,
      outcomes: [],
      events: [],
    } as never);

    await getScreeningLive("ses-s");
    expect(apiFetch).toHaveBeenLastCalledWith("/screening/sessions/ses-s");

    await resumeScreening("ses-s");
    expect(apiFetch).toHaveBeenLastCalledWith(
      "/screening/sessions/ses-s/resume",
      { method: "POST" },
    );

    const ack = await sendScreeningEvents("ses-s", 2, []);
    expect(apiFetch).toHaveBeenLastCalledWith(
      "/screening/sessions/ses-s/events",
      { method: "POST", body: { connection_epoch: 2, events: [] } },
    );
    expect(ack).toEqual({ accepted_sequence: 3, outcomes: [] });

    expect(await replayScreeningEvents("ses-s", 1, 4)).toEqual([]);
    expect(apiFetch).toHaveBeenLastCalledWith(
      "/screening/sessions/ses-s/events?after_epoch=1&after_sequence=4",
    );

    await completeScreening("ses-s", 2, 9);
    expect(apiFetch).toHaveBeenLastCalledWith(
      "/screening/sessions/ses-s/complete",
      { method: "POST", body: { connection_epoch: 2, final_sequence: 9 } },
    );
  });
});
