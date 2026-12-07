/**
 * The scripted candidate's microphone, installed into the page before any of
 * the application runs.
 *
 * Chromium's own fake capture (`--use-file-for-fake-audio-capture`) loops one
 * file on a fixed clock, which talks over a long question and is silent
 * through a short one: the conversation it produces is set by the file, not
 * by the interviewer. So getUserMedia is answered from Web Audio instead,
 * with a bus the harness plays answer clips into when the interviewer has
 * finished. Everything after getUserMedia is the application's own path: the
 * device check, LiveKit's publication, the SFU, the agent.
 *
 * Each call gets a fresh destination on the same bus, because LiveKit and the
 * device check each stop the tracks they were given, and a stopped track
 * cannot be handed out again.
 *
 * It has to be self-contained: Playwright serialises the function into the
 * page, so it can use nothing from this module's scope.
 */
export function installScriptedMicrophone(): void {
  let context: AudioContext | undefined;
  let bus: GainNode | undefined;
  const ready = async (): Promise<{ context: AudioContext; bus: GainNode }> => {
    context ??= new AudioContext();
    bus ??= context.createGain();
    // The autoplay flag in the config lets this resume without a gesture.
    await context.resume();
    return { context, bus };
  };

  const devices = navigator.mediaDevices;
  const original = devices.getUserMedia.bind(devices);
  devices.getUserMedia = async (constraints?: MediaStreamConstraints) => {
    if (!constraints?.audio || constraints.video) {
      return original(constraints);
    }
    const { context: audio, bus: input } = await ready();
    const destination = audio.createMediaStreamDestination();
    input.connect(destination);
    return destination.stream;
  };

  (
    window as unknown as {
      __prepeetCandidate: { say(base64: string): Promise<number> };
    }
  ).__prepeetCandidate = {
    // Plays one WAV clip into the microphone and resolves when it has
    // finished, with its length in milliseconds.
    async say(base64: string): Promise<number> {
      const { context: audio, bus: input } = await ready();
      const bytes = Uint8Array.from(atob(base64), (char) => char.charCodeAt(0));
      const buffer = await audio.decodeAudioData(bytes.buffer);
      const source = audio.createBufferSource();
      source.buffer = buffer;
      source.connect(input);
      await new Promise<void>((resolve) => {
        source.onended = () => resolve();
        source.start();
      });
      return buffer.duration * 1000;
    },
  };
}
