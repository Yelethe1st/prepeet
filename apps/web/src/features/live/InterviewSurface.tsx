"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import type { LiveHealth } from "@/lib/rtc/health";
import type { Speaker } from "@/lib/rtc/speakers";

import { replayEvents, type Replay, type SurfaceSession } from "./api";
import {
  CaptionHistory,
  CaptionPanel,
  ControlBar,
  EndDialog,
  InterviewerAbsent,
  Stage,
  TopStrip,
  speakingLines,
  useCaptionLines,
  useInterviewClock,
  useLiveContext,
  useShortcuts,
} from "./InterviewSurfaceParts";

/**
 * The live interview surface: RTC-06, ported from the prototype's
 * candidate-session-live.html on top of RTC-01's shell and RTC-03's
 * recovery.
 *
 * Every state is words first: who is speaking, what the microphone is
 * doing, how the connection stands and how much time has passed are all
 * text, with colour and motion as reinforcement only. Push-to-talk works
 * by pointer and by keyboard and announces its changes. And nothing on
 * this screen scores anything: no articulation number, no filler count,
 * no correction appears during an answer, which the help panel says in so
 * many words.
 *
 * Captions are the durable timeline read back through replay, never a
 * parallel channel that could disagree with the evidence; the elapsed
 * clock rides the same segments, so a refresh resumes the timer from the
 * record rather than from zero.
 */

/** What the surface needs from the room: the microphone, nothing more. */
export interface MicrophoneControl {
  setMicrophoneEnabled(enabled: boolean): Promise<unknown>;
}

export function InterviewSurface({
  sessionId,
  session,
  replay = replayEvents,
  mic,
  subscribeSpeakers,
  paused,
  health,
  onEndConfirmed,
  onDoneSpeaking,
  onDoneAnswering,
}: {
  sessionId: string;
  session: SurfaceSession;
  /**
   * Where captions are read from. Practice and screening replay the same
   * timeline on different routes (IAM-06), so the caller names the route;
   * practice's is the default.
   */
  replay?: Replay;
  mic: MicrophoneControl;
  subscribeSpeakers: (onChange: (speaker: Speaker) => void) => () => void;
  /** True while recovery runs: the timer stops with the connection. */
  paused: boolean;
  /**
   * RTC-07's readings from the room: whether the interviewer is there and
   * whether the candidate's own connection is holding. Absent reads as
   * healthy.
   */
  health?: LiveHealth;
  onEndConfirmed: () => void;
  /**
   * Called when the candidate releases push-to-talk, which is them saying
   * they have finished this answer. Better information than any threshold
   * over their audio, so the turn closes on it rather than after a silence:
   * making somebody who told us wait to be believed is the small rudeness
   * this removes.
   */
  onDoneSpeaking?: () => void;
  /**
   * Called when the candidate presses "Done answering": the accessible
   * explicit ending, from a control they can reach rather than a threshold
   * over their audio. Under an explicit turn mode it is the only way an
   * answer ends, so it has to be keyboard and screen-reader operable.
   */
  onDoneAnswering?: () => void;
}) {
  const isScreening = session.mode === "screening";
  // Absent for screening: the campaign's plan sets the pace, and a length
  // the surface made up would be a promise nobody made.
  const plannedMinutes = session.config?.minutes;
  const plannedSeconds =
    plannedMinutes === undefined ? undefined : plannedMinutes * 60;
  const hasCatalogueIds = Boolean(
    session.config?.persona || session.config?.role || session.config?.shape,
  );

  const [speaker, setSpeaker] = useState<Speaker>(null);
  // PRO-01: the surface opens as the prepare screen left it. The session
  // records the choices at start, so a refresh of this page opens the same
  // way. Both stay the candidate's to change mid-interview; what the server
  // paces by was fixed at start and does not follow a mid-interview switch,
  // because a clock that moved under an answer would be measuring it twice.
  // With nothing recorded, captions are on and the microphone is open,
  // which is the prototype's own starting state.
  const chosen = session.adjustments;
  const [muted, setMuted] = useState(chosen?.push_to_talk ?? false);
  const [pttOn, setPttOn] = useState(chosen?.push_to_talk ?? false);
  const [talking, setTalking] = useState(false);
  const [captionsOn, setCaptionsOn] = useState(chosen?.captions ?? true);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [endOpen, setEndOpen] = useState(false);
  const [announcement, setAnnouncement] = useState("");
  const warnedFive = useRef(false);

  const announce = useCallback((text: string) => {
    setAnnouncement(text);
  }, []);

  const context = useLiveContext(hasCatalogueIds);

  useEffect(() => subscribeSpeakers(setSpeaker), [subscribeSpeakers]);

  // The microphone transmits when the mode says so: open microphone unless
  // muted, push-to-talk only while held. The room is told on every change.
  const transmitting = pttOn ? talking : !muted;
  useEffect(() => {
    void mic.setMicrophoneEnabled(transmitting);
  }, [mic, transmitting]);

  // The release, not the mode. Turning push-to-talk on says nothing about
  // whether an answer is finished; letting go of the key does, and only the
  // transition from talking to not-talking is that moment.
  const wasTalking = useRef(false);
  useEffect(() => {
    if (pttOn && wasTalking.current && !talking) {
      onDoneSpeaking?.();
    }
    wasTalking.current = talking;
  }, [pttOn, talking, onDoneSpeaking]);

  const captions = useCaptionLines(sessionId, replay);

  // The clock: one honest second at a time while the interview runs.
  // Reconnecting does not count against the candidate, so the tick pauses
  // with the connection (SES-05's rule, rendered).
  //
  // An interviewer who has stopped responding stops it too (RTC-07): the
  // ADR's position is that the interview pauses rather than continuing
  // degraded, and minutes spent talking to nobody are not interview time.
  const interviewerAbsent = health?.interviewerAbsent ?? false;
  const unstable = health?.unstable ?? false;
  const clockStopped = paused || interviewerAbsent;
  const elapsed = useInterviewClock(clockStopped);

  // The prototype's announcement for an unstable connection, said once per
  // change rather than on every render. Adjusted while rendering rather
  // than in an effect, so the announcement lands in the same render as the
  // pill that says it.
  const [heardUnstable, setHeardUnstable] = useState(false);
  if (unstable !== heardUnstable) {
    setHeardUnstable(unstable);
    if (unstable) {
      setAnnouncement("Connection unstable. Audio may drop for a moment.");
    }
  }

  useEffect(() => {
    if (
      plannedSeconds !== undefined &&
      !warnedFive.current &&
      elapsed >= plannedSeconds - 300
    ) {
      warnedFive.current = true;
      announce(
        `Five minutes left of the planned interview length. The planned length is ${plannedMinutes} minutes.`,
      );
    }
  }, [elapsed, plannedSeconds, plannedMinutes, announce]);

  const persona = context?.personas.find(
    (candidate) => candidate.id === session.config?.persona,
  );
  const role = context?.roles.find(
    (candidate) => candidate.id === session.config?.role,
  );
  const shape = context?.shapes.find(
    (candidate) => candidate.id === session.config?.shape,
  );
  const personaName = persona?.name ?? "Your interviewer";
  const initials = personaName.slice(0, 2).toUpperCase();

  const setMutedAnnounced = useCallback(
    (next: boolean) => {
      setMuted(next);
      announce(next ? "Microphone muted." : "Microphone unmuted.");
    },
    [announce],
  );

  const setPtt = useCallback(
    (next: boolean) => {
      setPttOn(next);
      setTalking(false);
      // Push-to-talk implies muted until held; open microphone starts live.
      setMuted(next);
      announce(
        next
          ? "Push-to-talk enabled. Hold the space bar, or press and hold the microphone button, to speak."
          : "Open microphone enabled. Your microphone stays on unless you mute it.",
      );
    },
    [announce],
  );

  const startTalking = useCallback(() => {
    setTalking((already) => {
      if (!already) {
        announce("Microphone open.");
      }
      return true;
    });
  }, [announce]);

  const stopTalking = useCallback(() => {
    setTalking((was) => {
      if (was) {
        announce("Microphone closed.");
      }
      return false;
    });
  }, [announce]);

  useShortcuts({
    pttOn,
    muted,
    endOpen,
    setEndOpen,
    setCaptionsOn,
    setMutedAnnounced,
    startTalking,
    stopTalking,
    onDoneAnswering,
    announce,
  });

  const latest = captions.lines.at(-1);
  const blockedWhileSpeaking = speaker === "user" && !transmitting;

  const { speakerLine, youLine, waveNote } = speakingLines(
    speaker,
    transmitting,
    personaName,
  );

  return (
    <div className="mx-auto flex min-h-[70vh] w-full max-w-[860px] flex-col gap-6">
      {/* Announcements: one polite region, fed by every state change. */}
      <p
        aria-live="polite"
        role="status"
        data-testid="announcer"
        className="sr-only"
      >
        {announcement}
      </p>

      <TopStrip
        elapsed={elapsed}
        plannedSeconds={plannedSeconds}
        paused={paused}
        interviewerAbsent={interviewerAbsent}
        unstable={unstable}
        isScreening={isScreening}
      />

      {interviewerAbsent && !paused ? (
        <InterviewerAbsent isScreening={isScreening} />
      ) : null}

      <Stage
        isScreening={isScreening}
        shapeName={shape?.name}
        roleTitle={role?.title}
        plannedMinutes={plannedMinutes}
        initials={initials}
        personaName={personaName}
        personaStyle={persona?.style}
        speakerLine={speakerLine}
        youLine={youLine}
        waveNote={waveNote}
        blockedWhileSpeaking={blockedWhileSpeaking}
        pttOn={pttOn}
        onUnmute={() => setMutedAnnounced(false)}
      />

      <CaptionPanel
        captionsOn={captionsOn}
        latest={latest}
        personaName={personaName}
        lineCount={captions.lines.length}
        onOpenHistory={() => setHistoryOpen(true)}
      />

      <ControlBar
        captionsOn={captionsOn}
        onToggleCaptions={() => setCaptionsOn((on) => !on)}
        pttOn={pttOn}
        talking={talking}
        muted={muted}
        setMutedAnnounced={setMutedAnnounced}
        startTalking={startTalking}
        stopTalking={stopTalking}
        setPtt={setPtt}
        onDoneAnswering={() => {
          onDoneAnswering?.();
          announce("You said you are done answering.");
        }}
        onEnd={() => setEndOpen(true)}
      />
      {historyOpen ? (
        <CaptionHistory
          lines={captions.lines}
          personaName={personaName}
          onClose={() => setHistoryOpen(false)}
        />
      ) : null}

      {endOpen ? (
        <EndDialog
          isScreening={isScreening}
          onCancel={() => setEndOpen(false)}
          onConfirm={onEndConfirmed}
        />
      ) : null}
    </div>
  );
}
