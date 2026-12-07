import { defineConfig, devices } from "@playwright/test";

/**
 * The real-stack latency harness (ICT-21), kept apart from the browser suite.
 *
 * playwright.config.ts serves a fresh build with the network stubbed, runs in
 * CI, and finishes in seconds. This runs one real interview against LiveKit,
 * the agent and the platform, spends vendor minutes, and takes as long as the
 * interview does, so it never runs in CI and nothing here is a gate.
 *
 * It serves no web of its own, unlike the browser suite. The API refuses an
 * unsafe request whose Origin is not the configured web origin, which is the
 * stack's own web on port 3000, so a second server on another port would be
 * refused at sign-in's first POST. The harness drives that web instead, which
 * must be started as a harness build: NEXT_PUBLIC_LATENCY_PROBE=true make dev.
 * The spec says so by name if it was not.
 */
export default defineConfig({
  testDir: "./e2e-latency",
  // The spec sets its own timeout from the interview's length.
  timeout: 20 * 60_000,
  retries: 0,
  // One session at a time. Two would share the machine's audio thread and
  // the agent's process, and measure each other.
  workers: 1,
  reporter: [["list"]],
  use: {
    ...devices["Desktop Chrome"],
    baseURL: process.env.PREPEET_WEB_URL ?? "http://localhost:3000",
    trace: "retain-on-failure",
    permissions: ["microphone"],
    launchOptions: {
      args: [
        // A microphone the browser believes in, so device enumeration and
        // the permission prompt behave as they would for a person. What it
        // hears comes from the scripted microphone, not from these.
        "--use-fake-ui-for-media-stream",
        "--use-fake-device-for-media-stream",
        // The scripted microphone and the interviewer's audio both play
        // without anybody clicking first.
        "--autoplay-policy=no-user-gesture-required",
      ],
    },
  },
});
