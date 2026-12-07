/**
 * How long the interviewer takes to answer, as the candidate hears it (ICT-21).
 *
 * ADR-0012's budget is end of the candidate's speech to the first audible
 * interviewer frame, measured in the browser. The agent's own step timings
 * (ICT-16) say where the composed loop spends its time, but a native engine
 * reports nothing comparable, and neither pipeline can see the network on
 * the way back. So the engine comparison takes this one measurement the same
 * way for both arms, from the two tracks the browser has: the local
 * microphone and the interviewer's remote audio.
 *
 * It runs only in the harness. An ordinary build never starts it, because it
 * listens to the candidate's microphone for a purpose they were not told
 * about outside a study they consented to.
 *
 * What it keeps is counts and durations. Levels are read and discarded; no
 * audio and nothing said is ever held.
 *
 * Two limits, recorded rather than hidden:
 * - The interviewer's level is read from the decoded track, before the
 *   output device, so the device's own playback buffer is not included. It
 *   is the same for both arms, so the comparison holds.
 * - Resolution is one sampling interval plus one analyser window, about
 *   20ms. Both are reported with the numbers.
 */

/** What the meter is tuned by. The defaults suit the harness's fake media. */
export interface ProbeThresholds {
  /** RMS on the microphone above which the candidate is speaking. */
  micLevel: number;
  /** RMS on the interviewer's track above which a frame is audible. */
  remoteLevel: number;
  /** Consecutive audible samples before the interviewer counts as speaking. */
  onsetSamples: number;
  /** Silence inside one interviewer utterance that does not end it. */
  remoteGapMs: number;
  /**
   * A reply that starts within this of the candidate's last sound began
   * while they were still speaking: talk-over, not a fast answer.
   */
  talkOverMs: number;
  /** The interval samples are taken at, reported with the numbers. */
  sampleIntervalMs: number;
}

const DEFAULTS: ProbeThresholds = {
  micLevel: 0.02,
  remoteLevel: 0.01,
  onsetSamples: 2,
  remoteGapMs: 250,
  talkOverMs: 50,
  sampleIntervalMs: 10,
};

/** One session's measurement, as the harness reads it. */
export interface LatencyReport {
  /** Replies measured: interviewer speech that followed candidate speech. */
  responses: number;
  latenciesMs: number[];
  /** Null with nothing measured, never zero. */
  p50Ms: number | null;
  p95Ms: number | null;
  /** Replies that began while the candidate was still speaking. */
  talkOvers: number;
  sampleIntervalMs: number;
}

/**
 * Nearest-rank percentile, so every value reported is one that was measured.
 * An interpolated p95 over ten replies is a number no reply took.
 */
export function percentile(values: number[], p: number): number | null {
  if (values.length === 0) {
    return null;
  }
  const sorted = [...values].sort((a, b) => a - b);
  const rank = Math.ceil((p / 100) * sorted.length);
  return sorted[Math.min(Math.max(rank, 1), sorted.length) - 1] ?? null;
}

/**
 * Turns paired level samples into replies and their latency.
 *
 * Pure, so every rule it applies is tested without audio.
 */
export class LatencyMeter {
  private readonly limits: ProbeThresholds;
  private readonly latencies: number[] = [];
  private talkOvers = 0;
  private lastMicAt: number | undefined;
  private candidateSpoke = false;
  private remoteAudible = false;
  private runStart: number | undefined;
  private runSamples = 0;
  // The candidate's last sound as it stood when the interviewer's sound
  // began. Microphone samples after that may be the reply's own echo.
  private micAtRunStart: number | undefined;
  private quietSince: number | undefined;

  constructor(limits: Partial<ProbeThresholds> = {}) {
    this.limits = { ...DEFAULTS, ...limits };
  }

  /** One instant's levels from both tracks, in increasing time. */
  sample(atMs: number, mic: number, remote: number): void {
    this.sampleRemote(atMs, remote);
    // While the interviewer is audible the microphone is not read as the
    // candidate: it is as likely to be the reply coming back through their
    // speakers, and speech over a reply is not an answer to time a reply by.
    if (!this.remoteAudible && mic >= this.limits.micLevel) {
      this.lastMicAt = atMs;
      this.candidateSpoke = true;
    }
  }

  private sampleRemote(atMs: number, remote: number): void {
    if (remote < this.limits.remoteLevel) {
      this.runStart = undefined;
      this.runSamples = 0;
      if (this.remoteAudible) {
        this.quietSince ??= atMs;
        if (atMs - this.quietSince >= this.limits.remoteGapMs) {
          this.remoteAudible = false;
          this.quietSince = undefined;
        }
      }
      return;
    }
    this.quietSince = undefined;
    if (this.remoteAudible) {
      return;
    }
    if (this.runStart === undefined) {
      this.runStart = atMs;
      this.micAtRunStart = this.lastMicAt;
    }
    this.runSamples += 1;
    if (this.runSamples >= this.limits.onsetSamples) {
      this.remoteAudible = true;
      this.onset(this.runStart);
    }
  }

  // The interviewer started speaking at onsetAt. A reply only if the
  // candidate spoke since the interviewer last did; the opening and an
  // interviewer resuming its own turn answer nobody.
  private onset(onsetAt: number): void {
    if (!this.candidateSpoke || this.micAtRunStart === undefined) {
      return;
    }
    this.candidateSpoke = false;
    const latency = onsetAt - this.micAtRunStart;
    if (latency <= this.limits.talkOverMs) {
      this.talkOvers += 1;
      return;
    }
    this.latencies.push(latency);
  }

  /**
   * Whether the interviewer is speaking now, gaps inside an utterance
   * included. The harness's scripted candidate waits on it, so it answers
   * after the interviewer has finished rather than on a fixed clock that
   * would talk over a long question.
   */
  interviewerAudible(): boolean {
    return this.remoteAudible;
  }

  report(): LatencyReport {
    return {
      responses: this.latencies.length,
      latenciesMs: [...this.latencies],
      p50Ms: percentile(this.latencies, 50),
      p95Ms: percentile(this.latencies, 95),
      talkOvers: this.talkOvers,
      sampleIntervalMs: this.limits.sampleIntervalMs,
    };
  }
}

/**
 * Whether this build runs the probe: only a harness build, which sets
 * `NEXT_PUBLIC_LATENCY_PROBE=true`. Read at build time, so an ordinary build
 * carries the flag as false and never starts it.
 */
export function latencyProbeEnabled(
  flag: string | undefined = process.env.NEXT_PUBLIC_LATENCY_PROBE,
): boolean {
  return flag === "true";
}

/** A live reading of one track's level. */
export interface Level {
  read(): number;
  close(): void;
}

/** The Web Audio surface webAudioLevel needs; AudioContext has it. */
export interface LevelContext {
  createMediaStreamSource(stream: MediaStream): {
    connect(node: never): unknown;
    disconnect(): void;
  };
  createAnalyser(): {
    fftSize: number;
    getFloatTimeDomainData(into: Float32Array): void;
    disconnect(): void;
  };
}

/**
 * A track's level as the RMS of its latest analyser window. 512 samples is
 * about 11ms at 48kHz, which is the measurement's resolution floor.
 */
export function webAudioLevel(
  track: MediaStreamTrack,
  context: LevelContext,
): Level {
  const source = context.createMediaStreamSource(new MediaStream([track]));
  const analyser = context.createAnalyser();
  analyser.fftSize = 512;
  source.connect(analyser as never);
  const window = new Float32Array(analyser.fftSize);
  return {
    read() {
      analyser.getFloatTimeDomainData(window);
      let sum = 0;
      for (const value of window) {
        sum += value * value;
      }
      return Math.sqrt(sum / window.length);
    },
    close() {
      source.disconnect();
      analyser.disconnect();
    },
  };
}

interface AudioPublication {
  kind?: string;
  track?: { mediaStreamTrack?: MediaStreamTrack };
}

/** The structural surface the probe needs; livekit-client's Room has it. */
export interface ProbeRoom {
  localParticipant: { audioTrackPublications: Map<string, AudioPublication> };
  remoteParticipants: Map<
    string,
    {
      identity: string;
      audioTrackPublications: Map<string, AudioPublication>;
    }
  >;
  on(event: string, handler: (...args: never[]) => void): unknown;
  off(event: string, handler: (...args: never[]) => void): unknown;
}

/** What the harness reads: the measurement, and whether to answer yet. */
export interface ProbeHandle {
  report(): LatencyReport;
  interviewerAudible(): boolean;
}

interface ProbeOptions {
  levelOf?: (track: MediaStreamTrack) => Level;
  now?: () => number;
  publish?: (probe: ProbeHandle | undefined) => void;
}

/** Where the harness reads it: `window.__prepeetLatency`. */
function publishOnWindow(probe: ProbeHandle | undefined): void {
  const target = window as unknown as { __prepeetLatency?: ProbeHandle };
  if (probe) {
    target.__prepeetLatency = probe;
  } else {
    delete target.__prepeetLatency;
  }
}

function firstAudio(
  publications: Map<string, AudioPublication> | undefined,
): MediaStreamTrack | undefined {
  for (const publication of publications?.values() ?? []) {
    if (publication.track?.mediaStreamTrack) {
      return publication.track.mediaStreamTrack;
    }
  }
  return undefined;
}

/**
 * Measures one connection: the candidate's microphone against the
 * interviewer's audio, sampled together, published for the harness to read.
 * Returns the stop, which releases every reader and listener it opened.
 */
export function startLatencyProbe(
  room: ProbeRoom,
  agentIdentity: string,
  options: ProbeOptions = {},
): () => void {
  let context: AudioContext | undefined;
  const levelOf =
    options.levelOf ??
    ((track: MediaStreamTrack) =>
      webAudioLevel(track, (context ??= new AudioContext())));
  const now = options.now ?? (() => performance.now());
  const publish = options.publish ?? publishOnWindow;
  const meter = new LatencyMeter();
  let mic: Level | undefined;
  let voice: Level | undefined;

  const listenToMic = (track: MediaStreamTrack): void => {
    mic?.close();
    mic = levelOf(track);
  };
  const listenToVoice = (track: MediaStreamTrack): void => {
    voice?.close();
    voice = levelOf(track);
  };

  const initialMic = firstAudio(room.localParticipant.audioTrackPublications);
  if (initialMic) {
    listenToMic(initialMic);
  }
  const initialVoice = firstAudio(
    room.remoteParticipants.get(agentIdentity)?.audioTrackPublications,
  );
  if (initialVoice) {
    listenToVoice(initialVoice);
  }

  const onLocal = (publication: AudioPublication): void => {
    const track = publication.track?.mediaStreamTrack;
    if (publication.kind === "audio" && track) {
      listenToMic(track);
    }
  };
  const onSubscribed = (
    track: { kind?: string; mediaStreamTrack?: MediaStreamTrack },
    _publication: unknown,
    participant: { identity: string },
  ): void => {
    if (
      participant.identity === agentIdentity &&
      track.kind === "audio" &&
      track.mediaStreamTrack
    ) {
      listenToVoice(track.mediaStreamTrack);
    }
  };
  room.on("localTrackPublished", onLocal as (...a: never[]) => void);
  room.on("trackSubscribed", onSubscribed as (...a: never[]) => void);

  const interval = setInterval(() => {
    if (mic && voice) {
      meter.sample(now(), mic.read(), voice.read());
    }
  }, DEFAULTS.sampleIntervalMs);
  publish({
    report: () => meter.report(),
    interviewerAudible: () => meter.interviewerAudible(),
  });

  return () => {
    clearInterval(interval);
    room.off("localTrackPublished", onLocal as (...a: never[]) => void);
    room.off("trackSubscribed", onSubscribed as (...a: never[]) => void);
    mic?.close();
    voice?.close();
    void context?.close();
    publish(undefined);
  };
}
