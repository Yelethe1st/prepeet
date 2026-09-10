import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { RecordingPlayer } from "./RecordingPlayer";
import type { RecordingView } from "@/lib/api/recording";

/**
 * Replay, and the three absences that are not failures.
 *
 * ADR-0013 keeps two tracks rather than a mix so the candidate's acoustic
 * features stay theirs, which makes mixing this component's job. And a
 * session that chose transcript only kept a promise: saying "unavailable"
 * about a kept promise is the failure these tests exist to catch.
 */

const available: RecordingView = {
  session_id: "00000000-0000-7000-8000-0000000000e1",
  status: "available",
  note: "This is your own recording of this session.",
  tracks: [
    {
      track: "candidate",
      url: "https://store.example/candidate.webm?sig=1",
      expires_at: "2026-09-10T10:00:00Z",
      media_type: "audio/webm",
      size_bytes: 240_000,
    },
    {
      track: "interviewer",
      url: "https://store.example/interviewer.webm?sig=1",
      expires_at: "2026-09-10T10:00:00Z",
      media_type: "audio/webm",
      size_bytes: 180_000,
    },
  ],
};

describe("RecordingPlayer", () => {
  it("plays the candidate's own track and carries the interviewer's beside it", () => {
    render(<RecordingPlayer recording={available} />);

    const own = screen.getByTestId("recording-candidate");
    expect(own).toHaveAttribute("src", available.tracks[0]?.url ?? "");
    expect(own).toHaveAttribute("controls");
    // One set of controls. A second visible player would let the two
    // voices drift apart while somebody is listening to them.
    expect(screen.getByTestId("recording-interviewer")).not.toHaveAttribute(
      "controls",
    );
    expect(screen.getByTestId("recording-interviewer")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
  });

  it("hands back a seek that moves both tracks to the same moment", () => {
    let seek: ((ms: number) => void) | undefined;
    render(
      <RecordingPlayer
        recording={available}
        onReady={(fn) => {
          seek = fn;
        }}
      />,
    );

    expect(seek).toBeTypeOf("function");
    seek?.(61_000);

    const own = screen.getByTestId("recording-candidate") as HTMLAudioElement;
    const other = screen.getByTestId(
      "recording-interviewer",
    ) as HTMLAudioElement;
    expect(own.currentTime).toBe(61);
    expect(other.currentTime).toBe(61);
  });

  it("says a transcript-only session was never recorded, not that it is unavailable", () => {
    const promised: RecordingView = {
      ...available,
      status: "not_recorded",
      note: "You chose transcript only for this session, so no audio was ever recorded.",
      tracks: [],
    };
    render(<RecordingPlayer recording={promised} />);

    const absent = screen.getByTestId("recording-absent");
    expect(absent).toHaveTextContent(/no audio was ever recorded/i);
    expect(absent.textContent?.toLowerCase()).not.toContain("unavailable");
    expect(screen.queryByTestId("recording-player")).toBeNull();
  });

  it("says the results are unaffected when a track is missing", () => {
    render(
      <RecordingPlayer
        recording={{
          ...available,
          status: "missing",
          note: "Part of this session's audio did not reach storage. Your transcript, results and coaching are complete and unaffected.",
          tracks: [],
        }}
      />,
    );

    expect(screen.getByTestId("recording-absent")).toHaveTextContent(
      /complete and unaffected/i,
    );
  });

  it("follows the lead track with the other, so the two cannot drift apart", () => {
    render(<RecordingPlayer recording={available} />);

    const own = screen.getByTestId("recording-candidate") as HTMLAudioElement;
    const other = screen.getByTestId(
      "recording-interviewer",
    ) as HTMLAudioElement;
    const played = vi.spyOn(other, "play").mockResolvedValue(undefined);
    const paused = vi.spyOn(other, "pause").mockImplementation(() => {});

    own.dispatchEvent(new Event("play"));
    expect(played).toHaveBeenCalled();

    own.dispatchEvent(new Event("pause"));
    expect(paused).toHaveBeenCalled();

    own.currentTime = 42;
    own.dispatchEvent(new Event("seeked"));
    expect(other.currentTime).toBe(42);
  });

  it("says the link expires when the audio does not load", async () => {
    render(<RecordingPlayer recording={available} />);

    fireEvent.error(screen.getByTestId("recording-candidate"));

    expect(await screen.findByTestId("recording-failed")).toHaveTextContent(
      /link expires/i,
    );
    // The transcript and the results are untouched, and it says so rather
    // than leaving somebody to wonder what else broke.
    expect(screen.getByTestId("recording-failed")).toHaveTextContent(
      /unaffected/i,
    );
  });

  it("a seek before the audio is ready does not break the page", () => {
    let seek: ((ms: number) => void) | undefined;
    render(
      <RecordingPlayer
        recording={available}
        onReady={(fn) => {
          seek = fn;
        }}
      />,
    );
    const own = screen.getByTestId("recording-candidate") as HTMLAudioElement;
    // Some browsers throw on assignment before the media is seekable. The
    // seek is a convenience and must never take the page with it.
    Object.defineProperty(own, "currentTime", {
      set() {
        throw new Error("not seekable yet");
      },
      get() {
        return 0;
      },
      configurable: true,
    });

    expect(() => seek?.(1000)).not.toThrow();
  });

  it("offers no seek when there is nothing to play", () => {
    const onReady = vi.fn();
    render(
      <RecordingPlayer
        recording={{ ...available, status: "pending", tracks: [] }}
        onReady={onReady}
      />,
    );

    // A seek into silence would be a control that does nothing, which
    // reads as broken rather than as absent.
    expect(onReady).not.toHaveBeenCalled();
  });
});
