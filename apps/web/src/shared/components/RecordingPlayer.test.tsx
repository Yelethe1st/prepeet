import { render, screen } from "@testing-library/react";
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
