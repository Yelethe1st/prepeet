import { mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

import { expect, test, type Page } from "@playwright/test";

import {
  chooseSelection,
  converse,
  harnessResult,
  type Catalogue,
} from "../src/lib/rtc/latency-harness";
import type { LatencyReport, ProbeHandle } from "../src/lib/rtc/latency-probe";
import { installScriptedMicrophone } from "./scripted-mic";

/**
 * One practice session against the real stack, measured as the candidate
 * hears it (ICT-21, and RTC-01's first box for Chromium).
 *
 * Signs a prepared person in, creates a practice session, passes the prepare
 * screen's microphone check, starts, and plays a scripted candidate into the
 * room until its clips run out or the interview ends. The probe's report is
 * written to a file per session. Which arm the session ran is the server's to
 * assign and the study's to record, so the file names the session and the
 * findings join on it.
 *
 * See e2e-latency/README.md for how to run it.
 */

/** Required: a harness build without these cannot do anything useful. */
function required(name: string): string {
  const value = process.env[name];
  if (!value) {
    throw new Error(
      `${name} is not set. The harness signs in as a prepared person; see e2e-latency/README.md.`,
    );
  }
  return value;
}

const clipsDir = resolve(
  process.env.PREPEET_LATENCY_CLIPS ?? join(__dirname, "clips"),
);
const outDir = resolve(
  process.env.PREPEET_LATENCY_OUT ?? join(__dirname, "..", "latency-results"),
);

/** The longest the harness waits for a session to finish composing. */
const COMPOSITION_MS = 5 * 60_000;

/** The longest one clip may take to play before the run is abandoned. */
const CLIP_MS = 60_000;

/** The answer clips in play order, and the one the device check hears. */
function loadClips(): { check: string; answers: string[] } {
  let names: string[];
  try {
    names = readdirSync(clipsDir).filter((name) => name.endsWith(".wav"));
  } catch {
    throw new Error(
      `No clips at ${clipsDir}. Generate them with make latency-clips, or point PREPEET_LATENCY_CLIPS at a folder of WAV files.`,
    );
  }
  const read = (name: string) =>
    readFileSync(join(clipsDir, name)).toString("base64");
  const answers = names
    .filter((name) => name !== "check.wav")
    .sort()
    .map(read);
  if (!names.includes("check.wav") || answers.length === 0) {
    throw new Error(
      `${clipsDir} needs check.wav and at least one answer clip beside it.`,
    );
  }
  return { check: read("check.wav"), answers };
}

type Probed = {
  __prepeetLatency?: ProbeHandle;
  __prepeetCandidate: { say(base64: string): Promise<number> };
};

async function getJson<T>(page: Page, path: string): Promise<T> {
  const response = await page.request.get(path);
  expect(response.ok(), `${path} answered ${response.status()}`).toBe(true);
  return (await response.json()) as T;
}

test("one practice session, measured as the candidate hears it", async ({
  page,
}) => {
  const clips = loadClips();
  const startedAt = new Date().toISOString();

  // The request context shares the page's cookies, so signing in here signs
  // the browser in too. It sends no Origin header, which the API's
  // cross-origin guard allows.
  const login = await page.request.post("/api/v1/auth/login", {
    data: {
      email: required("PREPEET_HARNESS_EMAIL"),
      password: required("PREPEET_HARNESS_PASSWORD"),
    },
  });
  expect(login.ok(), `sign-in answered ${login.status()}`).toBe(true);

  const [{ roles }, { shapes }, { personas }] = await Promise.all([
    getJson<{ roles: Catalogue["roles"] }>(page, "/api/v1/catalog/roles"),
    getJson<{ shapes: Catalogue["shapes"] }>(
      page,
      "/api/v1/catalog/interview-shapes",
    ),
    getJson<{ personas: Catalogue["personas"] }>(
      page,
      "/api/v1/catalog/personas",
    ),
  ]);
  const selection = chooseSelection(
    { roles, shapes, personas },
    {
      role: process.env.PREPEET_HARNESS_ROLE,
      shape: process.env.PREPEET_HARNESS_SHAPE,
      persona: process.env.PREPEET_HARNESS_PERSONA,
      minutes: process.env.PREPEET_HARNESS_MINUTES,
    },
  );
  // The interview's own length, plus composition, setting up and ending.
  test.setTimeout(selection.minutes * 60_000 + COMPOSITION_MS + 240_000);

  const consent = await getJson<{ version: string }>(
    page,
    "/api/v1/interviews/practice-consent",
  );
  const created = await page.request.post("/api/v1/interviews", {
    data: {
      mode: "practice",
      ...selection,
      recording: {
        preference: "audio_and_transcript",
        consent_version: consent.version,
      },
    },
  });
  expect(created.ok(), `creating answered ${created.status()}`).toBe(true);
  const sessionId = ((await created.json()) as { id: string }).id;

  await page.addInitScript(installScriptedMicrophone);
  await page.goto(`/session/${sessionId}/prepare`);
  // Bounded, because a clip whose audio never starts never ends either: one
  // run on a loaded machine waited out its whole 24-minute timeout inside
  // the device check's clip. Clips are seconds long; a minute is a failure.
  const say = (clip: string) =>
    Promise.race([
      page.evaluate(
        (base64) =>
          (window as unknown as Probed).__prepeetCandidate.say(base64),
        clip,
      ),
      page.waitForTimeout(CLIP_MS).then(() => {
        throw new Error(
          "A clip did not finish playing within a minute: the page's audio never ran. Rerun; if it repeats, the machine is too loaded to measure on.",
        );
      }),
    ]);

  // The prepare screen opens itself once composition is done. Five minutes,
  // because a cold local worker was measured at three and a half: a shorter
  // wait failed a run whose session became ready on its own.
  const testMic = page.getByRole("button", { name: "Test microphone" });
  await testMic.waitFor({ timeout: COMPOSITION_MS });
  await testMic.click();
  await say(clips.check);
  await expect(page.getByText("We heard you clearly.")).toBeVisible();
  await page.getByRole("checkbox", { name: /Record and transcribe/ }).check();
  await page.getByRole("button", { name: "Start interview" }).click();

  await page.waitForURL(`**/session/${sessionId}`);
  // The probe starts once the room is joined. If it does not, the page says
  // why: a room that failed to connect names its failure, and only a page
  // with no such notice means the web is not a harness build. One run on a
  // loaded machine blamed the flag for what was a join that timed out.
  const started = await page
    .waitForFunction(
      () => Boolean((window as unknown as Probed).__prepeetLatency),
      null,
      { timeout: 30_000 },
    )
    .then(() => true)
    .catch(() => false);
  if (!started) {
    const notice = page
      .getByRole("main")
      .getByRole("alert")
      .getByRole("heading");
    if (await notice.count()) {
      throw new Error(
        `The room did not connect: "${await notice.first().textContent()}". Check LiveKit, and that the machine is not too loaded to join.`,
      );
    }
    throw new Error(
      "The probe never started. Start the stack with NEXT_PUBLIC_LATENCY_PROBE=true make dev, so the web it serves is a harness build.",
    );
  }

  // The last report read, kept because the probe's global goes when the
  // room does, and an interview that ends itself takes it with it.
  let last: LatencyReport | undefined;
  const conversation = await converse(
    {
      interviewerAudible: async () => {
        const reading = await page.evaluate(() => {
          const probe = (window as unknown as Probed).__prepeetLatency;
          return probe
            ? { audible: probe.interviewerAudible(), report: probe.report() }
            : undefined;
        });
        last = reading?.report ?? last;
        return reading?.audible ?? false;
      },
      say: async (clip) => {
        await say(clips.answers[clip]!);
      },
      ended: async () =>
        (await page.evaluate(
          () => !(window as unknown as Probed).__prepeetLatency,
        )) || (await page.getByText("The connection has ended").isVisible()),
      now: () => Date.now(),
      sleep: (ms) => page.waitForTimeout(ms),
    },
    clips.answers.length,
  );

  expect(last, "the probe produced no report").toBeDefined();
  const result = harnessResult({
    sessionId,
    label: process.env.PREPEET_HARNESS_LABEL,
    startedAt,
    selection,
    conversation,
    report: last!,
  });
  mkdirSync(outDir, { recursive: true });
  const file = join(
    outDir,
    `${startedAt.replace(/[:.]/g, "-")}-${sessionId}.json`,
  );
  writeFileSync(file, `${JSON.stringify(result, null, 2)}\n`);
  await test.info().attach("latency", {
    body: JSON.stringify(result, null, 2),
    contentType: "application/json",
  });
  console.log(
    `session ${sessionId}: ${result.latency.responses} replies, p50 ${result.latency.p50Ms}ms, p95 ${result.latency.p95Ms}ms, ${result.latency.talkOvers} talk-overs -> ${file}`,
  );

  // Ended after the result is written, so a failure here cannot lose a
  // measurement, and with a short timeout, so it cannot hang a run either.
  if (conversation.endedBy !== "ended") {
    await page
      .getByRole("button", { name: "End interview" })
      .first()
      .click({ timeout: 30_000 });
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "End interview" })
      .click({ timeout: 30_000 });
  }
});
