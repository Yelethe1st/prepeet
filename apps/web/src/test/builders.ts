import type { components } from "@contracts";

/**
 * Test data builders (T-18, PLT-10's last box).
 *
 * A test should state what matters to it and inherit the rest. The interview
 * session is the fixture the web suites repeat most, written out whole in
 * test after test with one field different; here it is written once, typed
 * against the contract so it cannot drift from what the API answers, and a
 * test names only the fields its assertion depends on.
 */

type InterviewSession = components["schemas"]["InterviewSession"];

/** The overrides a test may give: any field, and any part of the config. */
type SessionOverrides = Omit<Partial<InterviewSession>, "config"> & {
  config?: Partial<InterviewSession["config"]>;
};

/**
 * A practice session, ready to start, unless a test says otherwise. The
 * config is merged rather than replaced, so changing the persona keeps the
 * role and shape.
 */
export function anInterviewSession(
  overrides: SessionOverrides = {},
): InterviewSession {
  const { config, ...rest } = overrides;
  return {
    id: "00000000-0000-7000-8000-0000000000e1",
    mode: "practice",
    state: "ready",
    recording_preference: "audio_and_transcript",
    consent_version: "1.0.0",
    created_at: "2026-08-26T10:00:00Z",
    ...rest,
    config: {
      discipline: "software-engineering",
      role: "rl_swe",
      shape: "shape_technical",
      minutes: 40,
      persona: "per_ravi",
      ...config,
    },
  };
}
