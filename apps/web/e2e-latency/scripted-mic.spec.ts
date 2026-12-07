import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";

import { expect, test } from "@playwright/test";

import { installScriptedMicrophone } from "./scripted-mic";

/**
 * The scripted microphone in a real Chromium, with no stack behind it.
 *
 * jsdom has no Web Audio, so this is the only place that proves the harness's
 * candidate is heard at all: that a clip played into the bus arrives on a
 * getUserMedia stream loudly enough to pass the prepare screen's check and
 * the probe's speech threshold, and that the microphone is silent between
 * clips, which is what lets the probe find the end of an answer. A run of the
 * real harness that measured nothing would otherwise be indistinguishable
 * from an interviewer that never replied.
 */

const clips = resolve(
  process.env.PREPEET_LATENCY_CLIPS ?? join(__dirname, "clips"),
);

// The thresholds the clip has to clear: checks.ts's peak and the probe's RMS.
const DEVICE_CHECK_PEAK = 0.04;
const PROBE_MIC_LEVEL = 0.02;

test("a clip played into the scripted microphone is heard on its stream", async ({
  page,
}) => {
  // getUserMedia needs a secure context; a routed https page is one.
  await page.route("https://harness.invalid/", (route) =>
    route.fulfill({ contentType: "text/html", body: "<html></html>" }),
  );
  await page.addInitScript(installScriptedMicrophone);
  await page.goto("https://harness.invalid/");

  const check = readFileSync(join(clips, "check.wav")).toString("base64");
  const heard = await page.evaluate(async (clip) => {
    const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    const context = new AudioContext();
    await context.resume();
    const analyser = context.createAnalyser();
    analyser.fftSize = 512;
    context.createMediaStreamSource(stream).connect(analyser);
    const window_ = new Float32Array(analyser.fftSize);
    let peak = 0;
    let loudestRms = 0;
    const read = () => {
      analyser.getFloatTimeDomainData(window_);
      let sum = 0;
      for (const value of window_) {
        sum += value * value;
        peak = Math.max(peak, Math.abs(value));
      }
      return Math.sqrt(sum / window_.length);
    };
    const sampler = setInterval(() => {
      loudestRms = Math.max(loudestRms, read());
    }, 10);
    const candidate = (
      window as unknown as {
        __prepeetCandidate: { say(base64: string): Promise<number> };
      }
    ).__prepeetCandidate;
    const lengthMs = await candidate.say(clip);
    clearInterval(sampler);
    await new Promise((done) => setTimeout(done, 200));
    const afterRms = read();
    return { peak, loudestRms, afterRms, lengthMs };
  }, check);

  expect(heard.lengthMs).toBeGreaterThan(1000);
  expect(heard.peak).toBeGreaterThan(DEVICE_CHECK_PEAK);
  expect(heard.loudestRms).toBeGreaterThan(PROBE_MIC_LEVEL);
  expect(heard.afterRms).toBeLessThan(PROBE_MIC_LEVEL);
});

test("a second request for the microphone is answered after the first was stopped", async ({
  page,
}) => {
  // The device check stops its tracks, then LiveKit asks again.
  await page.route("https://harness.invalid/", (route) =>
    route.fulfill({ contentType: "text/html", body: "<html></html>" }),
  );
  await page.addInitScript(installScriptedMicrophone);
  await page.goto("https://harness.invalid/");

  const states = await page.evaluate(async () => {
    const first = await navigator.mediaDevices.getUserMedia({ audio: true });
    first.getTracks().forEach((track) => track.stop());
    const second = await navigator.mediaDevices.getUserMedia({ audio: true });
    return second.getAudioTracks().map((track) => track.readyState);
  });

  expect(states).toEqual(["live"]);
});
