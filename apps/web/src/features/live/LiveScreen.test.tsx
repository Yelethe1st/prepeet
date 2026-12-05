import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ConnectionFailure, type LiveConnection } from "@/lib/rtc/connection";

import { LiveScreen, screeningLive } from "./LiveScreen";
import * as liveApi from "./api";
import { stashGrant } from "@/lib/rtc/grant";
import { resetGrantMemoryForTests } from "@/lib/rtc/grant";

const push = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push, replace: push }),
}));

const connectLive = vi.fn();
vi.mock("./api");
vi.mock("@/lib/rtc/connection", async (importOriginal) => {
  const original =
    await importOriginal<typeof import("@/lib/rtc/connection")>();
  return {
    ...original,
    connectLive: (...args: unknown[]) => connectLive(...args),
  };
});

/**
 * The live route's connection lifecycle: RTC-01's boxes from the screen's
 * side. A missing grant and every failure kind land on a named explanation
 * with a way forward, never a spinner; leaving the screen ends the
 * connection, which is what releases the microphone.
 */

function liveConnection(): {
  connection: LiveConnection;
  endCalls: () => number;
} {
  let ends = 0;
  return {
    connection: {
      room: {} as LiveConnection["room"],
      end: async () => {
        ends++;
      },
    },
    endCalls: () => ends,
  };
}

function freshGrant(sessionId = "ses-1"): void {
  stashGrant({
    sessionId,
    url: "wss://rtc.test",
    room: sessionId,
    token: "tok",
    expiresAt: new Date(Date.now() + 60_000).toISOString(),
  });
}

function refused(code: string): ApiError {
  return new ApiError({ status: 409, code, message: code });
}

afterEach(() => {
  vi.useRealTimers();
  sessionStorage.clear();
  resetGrantMemoryForTests();
  connectLive.mockReset();
  push.mockReset();
  vi.mocked(liveApi.resumeInterview).mockReset();
  vi.mocked(liveApi.sendEvents).mockReset();
  vi.mocked(liveApi.getInterview).mockReset();
  vi.mocked(liveApi.completeInterview).mockReset();
  vi.mocked(liveApi.getScreeningLive).mockReset();
  vi.mocked(liveApi.resumeScreening).mockReset();
  vi.mocked(liveApi.sendScreeningEvents).mockReset();
  vi.mocked(liveApi.completeScreening).mockReset();
});

describe("server-owned endings", () => {
  it("releases the microphone and opens the receipt when the agent seals the session", async () => {
    freshGrant();
    const { connection, endCalls } = liveConnection();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      id: "ses-1",
      mode: "practice",
      state: "in_progress",
      config: { minutes: 15, role: "rl", shape: "sh", persona: "pe" },
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      id: "ses-1",
      state: "finalizing",
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    await waitFor(
      () => expect(push).toHaveBeenCalledWith("/session/ses-1/complete"),
      { timeout: 4000 },
    );
    expect(endCalls()).toBeGreaterThan(0);
    expect(liveApi.completeInterview).not.toHaveBeenCalled();
  });
});

describe("joining", () => {
  it("connects with the stashed grant and says the interview is live", async () => {
    freshGrant();
    const { connection } = liveConnection();
    connectLive.mockResolvedValue(connection);

    render(<LiveScreen sessionId="ses-1" />);

    expect(await screen.findByText(/you are live/i)).toBeInTheDocument();
    expect(connectLive).toHaveBeenCalledWith(
      expect.objectContaining({ url: "wss://rtc.test", token: "tok" }),
      expect.anything(),
    );
    expect(screen.getByText(/recording is on/i)).toBeInTheDocument();
  });

  it("a missing grant on a session that never started is a named path back, not a spinner", async () => {
    // Resume is the front door back in; only its refusal says the session
    // truly has nothing running to rejoin.
    vi.mocked(liveApi.resumeInterview).mockRejectedValue(
      refused("SESSION_NOT_RESUMABLE"),
    );

    render(<LiveScreen sessionId="ses-1" />);

    expect(
      await screen.findByText(/no live pass for this session/i),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /back to the prepare screen/i }),
    ).toHaveAttribute("href", "/session/ses-1/prepare");
    expect(connectLive).not.toHaveBeenCalled();
  });

  it("a refresh resumes into the same session instead of bouncing to prepare", async () => {
    const { connection } = liveConnection();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.resumeInterview).mockResolvedValue({
      session: {
        mode: "practice",
        config: { minutes: 40, role: "rl", shape: "sh", persona: "pe" },
        cursor: { connection_epoch: 2, accepted_sequence: 3 },
      },
      realtime: { url: "wss://rtc.test", token: "tok-2" },
      recovery: { previous_epoch: 1, accepted_sequence: 3, missing: [] },
    } as never);

    render(<LiveScreen sessionId="ses-1" />);

    // The full surface comes back, not the fallback: the resumed session
    // carries everything the framing needs.
    expect(await screen.findByRole("timer")).toBeInTheDocument();
    expect(connectLive).toHaveBeenCalledWith(
      expect.objectContaining({ url: "wss://rtc.test", token: "tok-2" }),
      expect.anything(),
    );
  });

  it("a lapsed reconnection window at mount says what happened and what happens next", async () => {
    vi.mocked(liveApi.resumeInterview).mockRejectedValue(
      refused("GRACE_EXPIRED"),
    );

    render(<LiveScreen sessionId="ses-1" />);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/reconnection window has passed/i);
    expect(alert).toHaveTextContent(/kept and is being finalized/i);
    expect(
      screen.getByRole("link", { name: /where your session stands/i }),
    ).toHaveAttribute("href", "/session/ses-1/complete");
  });

  it("a duplicate tab is refused rather than producing two live connections", async () => {
    freshGrant();
    const { connection } = liveConnection();
    connectLive.mockResolvedValue(connection);

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);

    render(<LiveScreen sessionId="ses-1" />);

    expect(await screen.findByText(/open in another tab/i)).toBeInTheDocument();
    // One connection: the second tab never joined.
    expect(connectLive).toHaveBeenCalledTimes(1);
  });
});

describe("failures are named with recovery steps", () => {
  it.each([
    ["unauthorized", /pass has expired/i, /press start again/i],
    ["microphone", /microphone/i, /allow the microphone/i],
    ["unreachable", /could not reach/i, /connection|network/i],
  ] as const)("%s", async (kind, what, recovery) => {
    freshGrant();
    connectLive.mockRejectedValue(new ConnectionFailure(kind, new Error("x")));

    render(<LiveScreen sessionId="ses-1" />);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(what);
    expect(screen.getByText(recovery)).toBeInTheDocument();
    expect(screen.queryByText(/you are live/i)).not.toBeInTheDocument();
  });
});

describe("the candidate's own endings reach the interviewer", () => {
  // The agent assembles answers live and cannot wait for the timeline to be
  // polled, so both explicit endings travel over the room's data channel as
  // well as into the record. Push-to-talk used to reach only the record, and
  // under an explicit turn mode a push-to-talk candidate then had no way to
  // end an answer the interviewer would hear.
  function roomWithData(): {
    connection: LiveConnection;
    published: () => { type: string; topic?: string }[];
  } {
    const sent: { type: string; topic?: string }[] = [];
    const room = {
      localParticipant: {
        setMicrophoneEnabled: async () => undefined,
        publishData: async (
          data: Uint8Array,
          options?: { reliable?: boolean; topic?: string },
        ) => {
          const message = JSON.parse(new TextDecoder().decode(data)) as {
            type: string;
          };
          sent.push({ type: message.type, topic: options?.topic });
        },
      },
      on: () => undefined,
      off: () => undefined,
    } as unknown as LiveConnection["room"];
    return {
      connection: { room, end: async () => undefined },
      published: () => sent,
    };
  }

  it("sends done answering and a push-to-talk release on the controller topic", async () => {
    freshGrant();
    const { connection, published } = roomWithData();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      id: "ses-1",
      mode: "practice",
      state: "in_progress",
      config: { minutes: 15, role: "rl", shape: "sh", persona: "pe" },
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    const user = userEvent.setup();

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");

    await user.click(screen.getByRole("button", { name: /done answering/i }));
    await waitFor(() =>
      expect(published()).toContainEqual({
        type: "done_answering",
        topic: "controller",
      }),
    );

    await user.click(
      screen.getByRole("button", { name: /switch to push-to-talk/i }),
    );
    const talk = screen.getByRole("button", {
      name: /press and hold to talk/i,
    });
    await user.pointer([{ keys: "[MouseLeft>]", target: talk }]);
    expect(published()).not.toContainEqual(
      expect.objectContaining({ type: "push_to_talk_released" }),
    );
    await user.pointer(["[/MouseLeft]"]);
    await waitFor(() =>
      expect(published()).toContainEqual({
        type: "push_to_talk_released",
        topic: "controller",
      }),
    );
  });
});

describe("noticing that nobody may be listening (RTC-07)", () => {
  it("names a weak connection on screen and records it in the timeline", async () => {
    freshGrant();
    const handlers = new Map<string, Set<(...args: unknown[]) => void>>();
    const room = {
      localParticipant: {
        identity: "user-1",
        setMicrophoneEnabled: async () => undefined,
      },
      remoteParticipants: new Map([
        ["interviewer", { identity: "interviewer" }],
      ]),
      on(event: string, handler: (...args: unknown[]) => void) {
        if (!handlers.has(event)) handlers.set(event, new Set());
        handlers.get(event)?.add(handler);
        return room;
      },
      off(event: string, handler: (...args: unknown[]) => void) {
        handlers.get(event)?.delete(handler);
        return room;
      },
    };
    connectLive.mockResolvedValue({
      room: room as unknown as LiveConnection["room"],
      end: async () => undefined,
    });
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      id: "ses-1",
      mode: "practice",
      state: "in_progress",
      config: { minutes: 15 },
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    vi.mocked(liveApi.sendEvents).mockResolvedValue({
      accepted_sequence: 0,
      outcomes: [],
    });

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");
    act(() => {
      for (const handler of handlers.get("connectionQualityChanged") ?? []) {
        handler("poor", { identity: "user-1" });
      }
    });

    expect(
      await screen.findByText("Connection unstable", { selector: "span" }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        vi
          .mocked(liveApi.sendEvents)
          .mock.calls.flatMap(([, , events]) => events),
      ).toContainEqual(
        expect.objectContaining({
          type: "connection.degraded",
          payload: { interviewer: "present", connection: "unstable" },
        }),
      ),
    );
  });

  it("stops watching the room when the screen goes", async () => {
    freshGrant();
    const handlers = new Map<string, Set<unknown>>();
    const room = {
      localParticipant: {
        identity: "user-1",
        setMicrophoneEnabled: async () => undefined,
      },
      remoteParticipants: new Map(),
      on(event: string, handler: unknown) {
        if (!handlers.has(event)) handlers.set(event, new Set());
        handlers.get(event)?.add(handler);
        return room;
      },
      off(event: string, handler: unknown) {
        handlers.get(event)?.delete(handler);
        return room;
      },
    };
    connectLive.mockResolvedValue({
      room: room as unknown as LiveConnection["room"],
      end: async () => undefined,
    });
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      id: "ses-1",
      mode: "practice",
      state: "in_progress",
      config: {},
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    vi.mocked(liveApi.sendEvents).mockResolvedValue({
      accepted_sequence: 0,
      outcomes: [],
    });

    const { unmount } = render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");
    expect(handlers.get("participantDisconnected")?.size).toBe(1);
    unmount();

    expect(handlers.get("participantDisconnected")?.size).toBe(0);
  });
});

describe("the engine comparison's latency probe (ICT-21)", () => {
  const roomWithHandlers = () => {
    const handlers = new Map<string, Set<unknown>>();
    const room = {
      localParticipant: {
        identity: "user-1",
        setMicrophoneEnabled: async () => undefined,
      },
      remoteParticipants: new Map(),
      on(event: string, handler: unknown) {
        if (!handlers.has(event)) handlers.set(event, new Set());
        handlers.get(event)?.add(handler);
        return room;
      },
      off(event: string, handler: unknown) {
        handlers.get(event)?.delete(handler);
        return room;
      },
    };
    connectLive.mockResolvedValue({
      room: room as unknown as LiveConnection["room"],
      end: async () => undefined,
    });
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      id: "ses-1",
      mode: "practice",
      state: "in_progress",
      config: {},
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    vi.mocked(liveApi.sendEvents).mockResolvedValue({
      accepted_sequence: 0,
      outcomes: [],
    });
    return handlers;
  };
  const reader = () =>
    (window as unknown as { __prepeetLatency?: unknown }).__prepeetLatency;

  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("runs in a harness build, for as long as the room does", async () => {
    vi.stubEnv("NEXT_PUBLIC_LATENCY_PROBE", "true");
    freshGrant();
    const handlers = roomWithHandlers();

    const { unmount } = render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");
    expect(handlers.get("trackSubscribed")?.size).toBeGreaterThan(0);
    expect(reader()).toBeTypeOf("function");
    unmount();

    expect(reader()).toBeUndefined();
  });

  it("never runs in an ordinary build", async () => {
    freshGrant();
    roomWithHandlers();

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");

    expect(reader()).toBeUndefined();
  });
});

describe("leaving releases everything", () => {
  it("the end button confirms mode-aware, ends the connection, seals at the cursor, and lands on the receipt", async () => {
    freshGrant();
    const { connection, endCalls } = liveConnection();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.getInterview).mockResolvedValue({
      mode: "practice",
      config: { minutes: 40, role: "rl", shape: "sh", persona: "pe" },
      cursor: { connection_epoch: 1, accepted_sequence: 7 },
    } as Awaited<ReturnType<typeof liveApi.getInterview>>);
    vi.mocked(liveApi.completeInterview).mockResolvedValue(
      {} as Awaited<ReturnType<typeof liveApi.completeInterview>>,
    );
    const user = userEvent.setup();

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByRole("timer");
    await user.click(screen.getByRole("button", { name: /end interview/i }));

    // Ending is an explicit, mode-aware confirmation, never one tap.
    const dialog = await screen.findByRole("alertdialog", {
      name: /end this interview early/i,
    });
    expect(dialog).toHaveTextContent(/retry this interview as many times/i);
    await user.click(
      within(dialog).getByRole("button", { name: /end interview/i }),
    );

    await waitFor(() => expect(endCalls()).toBe(1));
    await waitFor(() =>
      expect(liveApi.completeInterview).toHaveBeenCalledWith("ses-1", 1, 7),
    );
    expect(push).toHaveBeenCalledWith("/session/ses-1/complete");
  });

  it("unmounting ends the connection: navigation never leaves the microphone open", async () => {
    freshGrant();
    const { connection, endCalls } = liveConnection();
    connectLive.mockResolvedValue(connection);

    const { unmount } = render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);
    unmount();

    await waitFor(() => expect(endCalls()).toBe(1));
  });
});

describe("the room ending on its own", () => {
  it("shows the ended state when the connection reports it, not a stuck live screen", async () => {
    freshGrant();
    const { connection } = liveConnection();
    // The wrapper hands the screen its own onEnded; capture and fire it,
    // which is what a deliberate end elsewhere does.
    let ended: (() => void) | undefined;
    connectLive.mockImplementation(
      async (_grant: unknown, handlers: { onEnded: () => void }) => {
        ended = handlers.onEnded;
        return connection;
      },
    );

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);

    act(() => ended?.());

    expect(
      await screen.findByText(/connection has ended/i),
    ).toBeInTheDocument();
  });
});

describe("an unexpected drop runs the recovery chain", () => {
  function dropHarness(): {
    connection: LiveConnection;
    drop: () => void;
  } {
    const { connection } = liveConnection();
    let dropped: (() => void) | undefined;
    connectLive.mockImplementation(
      async (_grant: unknown, handlers: { onDropped: () => void }) => {
        dropped = handlers.onDropped;
        return connection;
      },
    );
    return { connection, drop: () => dropped?.() };
  }

  it("shows the ported overlay and announces the attempt to assistive technology", async () => {
    freshGrant();
    const { drop } = dropHarness();
    // The chain stays in its first attempt: resume does not answer yet.
    vi.mocked(liveApi.resumeInterview).mockImplementation(
      () => new Promise(() => undefined),
    );

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);

    act(() => drop());

    const overlay = await screen.findByRole("alertdialog", {
      name: /reconnecting to the interview/i,
    });
    expect(overlay).toHaveTextContent(/interview is paused/i);
    expect(overlay).toHaveTextContent(/safely recorded/i);
    // The attempt counter is a live region: each change is announced
    // without the dialog re-announcing itself.
    expect(screen.getByRole("status", { name: "" }).textContent).toMatch(
      /reconnection attempt 1 of 5/i,
    );
  });

  it("retry now runs the chain again and recovery is announced", async () => {
    freshGrant();
    const { drop } = dropHarness();
    vi.mocked(liveApi.sendEvents).mockResolvedValue({
      accepted_sequence: 0,
      outcomes: [],
    });
    vi.mocked(liveApi.resumeInterview)
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValue({
        session: { cursor: { connection_epoch: 2, accepted_sequence: 0 } },
        realtime: { url: "wss://rtc.test", token: "tok-2" },
        recovery: { previous_epoch: 1, accepted_sequence: 0, missing: [] },
      } as never);
    const user = userEvent.setup();

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);

    act(() => drop());
    await screen.findByRole("alertdialog");

    await user.click(screen.getByRole("button", { name: /retry now/i }));

    await waitFor(() =>
      expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument(),
    );
    expect(screen.getByText(/connection restored/i)).toBeInTheDocument();
  });

  it("a takeover by another connection is a named ending, not a retry loop", async () => {
    freshGrant();
    const { drop } = dropHarness();
    vi.mocked(liveApi.resumeInterview).mockRejectedValue(
      refused("EPOCH_STALE"),
    );

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);

    act(() => drop());

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/another connection took over/i);
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("a window that lapses mid-recovery lands on the expired explanation", async () => {
    freshGrant();
    const { drop } = dropHarness();
    vi.mocked(liveApi.resumeInterview).mockRejectedValue(
      refused("GRACE_EXPIRED"),
    );

    render(<LiveScreen sessionId="ses-1" />);
    await screen.findByText(/you are live/i);

    act(() => drop());

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/reconnection window has passed/i);
  });
});

describe("the screening live room", () => {
  // Joining runs a connect, a read and a flush before the timer renders;
  // under a loaded coverage run that outlasts findBy's one-second default.
  // The same room on the screening routes (IAM-06). Every call it makes is
  // a screening one, and it never touches a practice route, which would
  // refuse a screening session anyway.
  function practiceUntouched(): void {
    expect(liveApi.getInterview).not.toHaveBeenCalled();
    expect(liveApi.resumeInterview).not.toHaveBeenCalled();
    expect(liveApi.sendEvents).not.toHaveBeenCalled();
    expect(liveApi.completeInterview).not.toHaveBeenCalled();
  }

  it("joins with the grant, speaks the epoch the screening read gives, and seals on the screening route", async () => {
    freshGrant("ses-s");
    const { connection, endCalls } = liveConnection();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.getScreeningLive).mockResolvedValue({
      session_id: "ses-s",
      campaign_id: "cmp-1",
      state: "in_progress",
      employer: "Northwind Health",
      cursor: { connection_epoch: 1, accepted_sequence: 5 },
    });
    vi.mocked(liveApi.sendScreeningEvents).mockResolvedValue({
      accepted_sequence: 6,
      outcomes: [],
    });
    vi.mocked(liveApi.completeScreening).mockResolvedValue(
      {} as Awaited<ReturnType<typeof liveApi.completeScreening>>,
    );
    const user = userEvent.setup();

    render(<LiveScreen sessionId="ses-s" routes={screeningLive} />);
    await screen.findByRole("timer", {}, { timeout: 4000 });
    expect(screen.getByText(/screening interview/i)).toBeInTheDocument();
    expect(screen.queryByText(/minutes planned/i)).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /end interview/i }));
    const dialog = await screen.findByRole("alertdialog", {
      name: /end this interview early/i,
    });
    await user.click(
      within(dialog).getByRole("button", { name: /end interview/i }),
    );

    await waitFor(() => expect(endCalls()).toBe(1));
    await waitFor(() =>
      expect(liveApi.completeScreening).toHaveBeenCalledWith("ses-s", 1, 5),
    );
    expect(push).toHaveBeenCalledWith("/screening/session/ses-s/complete");
    await waitFor(() => expect(liveApi.sendScreeningEvents).toHaveBeenCalled());
    expect(vi.mocked(liveApi.sendScreeningEvents).mock.calls[0]?.[1]).toBe(1);
    practiceUntouched();
  });

  it("a refresh resumes onto the epoch the screening answer names", async () => {
    const { connection } = liveConnection();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.resumeScreening).mockResolvedValue({
      connection_epoch: 3,
      realtime: {
        url: "wss://rtc.test",
        room: "ses-s",
        token: "tok-3",
        expires_at: "2026-12-02T12:00:00Z",
      },
      timing: {
        policy_version: 1,
        reconnect_grace_seconds: 120,
        max_overrun_seconds: 300,
      },
      recovery: { previous_epoch: 2, accepted_sequence: 4, missing: [] },
    });
    vi.mocked(liveApi.getScreeningLive).mockResolvedValue({
      session_id: "ses-s",
      campaign_id: "cmp-1",
      state: "in_progress",
      employer: "Northwind Health",
      cursor: { connection_epoch: 3, accepted_sequence: 4 },
    });
    vi.mocked(liveApi.sendScreeningEvents).mockResolvedValue({
      accepted_sequence: 5,
      outcomes: [],
    });

    render(<LiveScreen sessionId="ses-s" routes={screeningLive} />);

    // The framing comes from a read, since the resume answer carries none.
    expect(
      await screen.findByRole("timer", {}, { timeout: 4000 }),
    ).toBeInTheDocument();
    expect(connectLive).toHaveBeenCalledWith(
      expect.objectContaining({ token: "tok-3" }),
      expect.anything(),
    );
    await waitFor(() => expect(liveApi.sendScreeningEvents).toHaveBeenCalled());
    expect(vi.mocked(liveApi.sendScreeningEvents).mock.calls[0]?.[1]).toBe(3);
    practiceUntouched();
  });

  it("points back to the screening prepare page when there is nothing to rejoin", async () => {
    vi.mocked(liveApi.resumeScreening).mockRejectedValue(
      refused("SESSION_NOT_RESUMABLE"),
    );
    render(<LiveScreen sessionId="ses-s" routes={screeningLive} />);
    expect(
      await screen.findByRole("link", { name: /back to the prepare screen/i }),
    ).toHaveAttribute("href", "/screening/session/ses-s/prepare");
  });

  it("observes a seal the agent made and lands on the screening receipt", async () => {
    freshGrant("ses-s");
    const { connection } = liveConnection();
    connectLive.mockResolvedValue(connection);
    vi.mocked(liveApi.getScreeningLive).mockResolvedValue({
      session_id: "ses-s",
      campaign_id: "cmp-1",
      state: "in_progress",
      employer: "Northwind Health",
      cursor: { connection_epoch: 1, accepted_sequence: 0 },
    });
    vi.mocked(liveApi.sendScreeningEvents).mockResolvedValue({
      accepted_sequence: 1,
      outcomes: [],
    });
    render(<LiveScreen sessionId="ses-s" routes={screeningLive} />);
    await screen.findByRole("timer", {}, { timeout: 4000 });
    vi.mocked(liveApi.getScreeningLive).mockResolvedValue({
      session_id: "ses-s",
      campaign_id: "cmp-1",
      state: "evaluating",
      employer: "Northwind Health",
    });
    await waitFor(
      () =>
        expect(push).toHaveBeenCalledWith("/screening/session/ses-s/complete"),
      { timeout: 4000 },
    );
    expect(liveApi.completeScreening).not.toHaveBeenCalled();
  });
});
