"use client";

import { useEffect, useRef, useState } from "react";

import type { RecordingView } from "@/lib/api/recording";

/**
 * Replay of the candidate's own session (ADR-0013, ART-05, PRC-01).
 *
 * Two tracks are stored rather than a mix, because delivery measurement
 * concerns the candidate's speech alone and a mix would put the
 * interviewer's voice inside their acoustic features. So the mixing
 * happens here, at playback: two audio elements on one clock, started and
 * seeked together. The candidate's track carries the controls, because it
 * is the one they are listening for.
 *
 * The absences are states rather than an error, and each has its own
 * words from the server. A session that chose transcript only kept a
 * promise, and reporting that as "unavailable" would report a kept
 * promise as a fault.
 */
export function RecordingPlayer({
  recording,
  onReady,
}: {
  recording: RecordingView;
  /**
   * Handed a seek function once audio exists, so the page's existing
   * timestamp controls drive the recording as well as the transcript.
   * ART-05's open box is exactly this: an observation that jumps to its
   * moment in the transcript should jump to it in the audio too.
   */
  onReady?: (seek: (ms: number) => void) => void;
}) {
  const candidate = useRef<HTMLAudioElement>(null);
  const interviewer = useRef<HTMLAudioElement>(null);
  const [failed, setFailed] = useState(false);

  const tracks = recording.tracks ?? [];
  const candidateTrack = tracks.find((track) => track.track === "candidate");
  const interviewerTrack = tracks.find(
    (track) => track.track === "interviewer",
  );
  const playable = recording.status === "available" && Boolean(candidateTrack);

  useEffect(() => {
    if (!playable || !onReady) {
      return;
    }
    onReady((ms: number) => {
      const seconds = ms / 1000;
      for (const element of [candidate.current, interviewer.current]) {
        if (element) {
          // A track that has not loaded yet throws on assignment in some
          // browsers; the seek is a convenience and must never break the
          // page it sits on.
          try {
            element.currentTime = seconds;
          } catch {
            // The element is not seekable yet. The next play starts from
            // the beginning, which is worse than seeking and better than
            // a broken page.
          }
        }
      }
    });
  }, [playable, onReady]);

  // The interviewer's track follows the candidate's rather than running
  // on its own clock: one set of controls, one position, and no way for
  // the two to drift apart while somebody is listening.
  useEffect(() => {
    const lead = candidate.current;
    const follow = interviewer.current;
    if (!lead || !follow) {
      return;
    }
    const play = () => void follow.play().catch(() => setFailed(true));
    const pause = () => follow.pause();
    const seek = () => {
      follow.currentTime = lead.currentTime;
    };
    lead.addEventListener("play", play);
    lead.addEventListener("pause", pause);
    lead.addEventListener("seeked", seek);
    return () => {
      lead.removeEventListener("play", play);
      lead.removeEventListener("pause", pause);
      lead.removeEventListener("seeked", seek);
    };
  }, [playable]);

  if (!playable) {
    return (
      <div
        className="rounded-md border border-border bg-surface-2 p-4 text-sm text-fg-2"
        data-testid="recording-absent"
      >
        {recording.note}
      </div>
    );
  }

  return (
    <div className="space-y-2" data-testid="recording-player">
      <audio
        ref={candidate}
        controls
        preload="none"
        src={candidateTrack?.url}
        className="w-full"
        aria-label="Your own voice in this session"
        onError={() => setFailed(true)}
        data-testid="recording-candidate"
      >
        <track kind="captions" label="No captions" />
      </audio>
      {interviewerTrack && (
        <audio
          ref={interviewer}
          preload="none"
          src={interviewerTrack.url}
          aria-hidden="true"
          data-testid="recording-interviewer"
        >
          <track kind="captions" label="No captions" />
        </audio>
      )}
      <p className="text-xs text-fg-3">{recording.note}</p>
      {failed && (
        <p className="text-sm text-fg-2" data-testid="recording-failed">
          The recording did not load. Its link expires after a while, so
          reloading this page usually fixes it. Your transcript and results are
          unaffected.
        </p>
      )}
    </div>
  );
}
