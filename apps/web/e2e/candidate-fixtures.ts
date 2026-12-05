import type { components } from "@contracts";

/**
 * A signed-in candidate with a practice history, answered at the network.
 *
 * A11Y-07's third box asks that no candidate surface scroll horizontally at
 * 320px. Those surfaces are behind sign-in and draw what the API returns, so
 * measuring them needs an API. A real one would add a database, a workflow
 * engine and an evaluation run to the dependencies of a layout test, so the
 * responses are answered here instead.
 *
 * Every response is typed against the generated contract, so a fixture that
 * drifts from the API fails the type check rather than rendering a state the
 * product can never reach.
 *
 * The content is long on purpose. A layout breaks on a long role title, a
 * long competency name, an unbroken quote or a long email address, not on
 * "Lorem". Each string here is the longest plausible version of itself.
 */

type Schema<K extends keyof components["schemas"]> = components["schemas"][K];

export const SESSION_ID = "01a0301d-aa10-7000-8f3e-0000000000a1";

const longCompetency = "Debugging, incident response and operational ownership";
const roleTitle =
  "Senior Backend Engineer, Payments Infrastructure and Reliability";

export const me: Schema<"CurrentUser"> = {
  user_id: "01a0301d-aa10-7000-8f3e-1234567890ab",
  email:
    "daniel.okonkwo.with.an.unusually.long.address@a-very-long-organisation-name.example.com",
  first_name: "Daniel",
  last_name: "Okonkwo-Hargreaves",
  email_verified: true,
  active_tenant_id: null,
  memberships: [],
  capabilities: [
    "candidate.practice.read_own",
    "candidate.practice.create",
    "candidate.profile.read_own",
    "candidate.profile.write_own",
    "session.participate",
  ],
};

export const disciplines: Schema<"DisciplineList"> = {
  disciplines: [
    { id: "software-engineering", name: "Software engineering" },
    { id: "nursing", name: "Nursing and midwifery" },
  ],
};

export const roles: Schema<"RoleList"> = {
  roles: [
    {
      id: "rl_swe",
      discipline: "software-engineering",
      title: roleTitle,
      organisation: "A large regulated payments company",
      competencies: [
        "comp_debugging",
        "comp_design",
        "comp_collaboration",
        "comp_ownership",
      ],
      shapes: ["shape_technical", "shape_behavioural"],
    },
  ],
};

export const shapes: Schema<"ShapeList"> = {
  shapes: [
    {
      id: "shape_technical",
      name: "Systems design deep-dive with an incident retrospective",
      description:
        "A single scenario explored in depth: how you would build it, how it fails, and how you would know.",
      minutes: [25, 40],
    },
    {
      id: "shape_behavioural",
      name: "Behavioural, competency-based",
      description:
        "Specific past situations, told in Situation, Task, Action, Result form.",
      minutes: [15, 25],
    },
  ],
};

export const personas: Schema<"PersonaList"> = {
  personas: [
    {
      id: "per_ravi",
      name: "Ravi Subramanian-Fairweather",
      style: "Direct, technical and quick to press on a vague answer",
      voice: "",
      description:
        "Asks for the specific number, the specific decision and who made it.",
      best_for: "Candidates who want to be pushed on detail",
      shapes: ["shape_technical"],
    },
  ],
};

export const drills: Schema<"DrillList"> = {
  drills: [
    {
      id: "drill_numbers",
      title: "Put a number on the result",
      minutes: 5,
      how: "Retell one answer and end it with what changed, measured, before anything else.",
      dimension: "pace",
    },
  ],
};

export const consent: Schema<"PracticeConsent"> = {
  version: "1.0.0",
  title: "What this practice session keeps",
  statements: [
    "Your voice is recorded, turned into a transcript, and evaluated against the rubric for this session.",
    "Nothing from a practice session is shared with any employer.",
  ],
  choices: {
    audio_and_transcript: {
      label: "Audio and transcript",
      explanation:
        "Keeps the recording so you can listen back to each answer next to its feedback.",
    },
    transcript_only: {
      label: "Transcript only",
      explanation: "Keeps the words but not the sound of your voice.",
      forfeits: [
        "Delivery feedback on pace, pauses and filler words cannot be produced without audio.",
      ],
    },
  },
};

export const profile: Schema<"CandidateProfile"> = {
  disciplines: ["software-engineering"],
  target_roles: ["rl_swe"],
  seniority: "senior",
  career_context:
    "Eight years in payments, most recently leading the on-call rotation for a settlement platform that moves money between eleven banks.",
  default_duration_minutes: 25,
  extended_time: true,
  captions: true,
  reduced_motion: false,
  notify_product_updates: false,
  notify_practice_reminders: true,
};

export const documents: Schema<"DocumentList"> = {
  documents: [
    {
      id: "01a0301d-aa10-7000-8f3e-0000000000d1",
      kind: "cv",
      version: 3,
      media_type: "application/pdf",
      size_bytes: 284_113,
      state: "stored",
      extraction_state: "extracted",
      sha256:
        "9f2c4e1b7a0d3f6e8c5b2a1d4e7f0a3b6c9d2e5f8a1b4c7d0e3f6a9b2c5d8e1f",
      created_at: "2026-11-01T09:00:00Z",
      stored_at: "2026-11-01T09:00:04Z",
    },
  ],
};

export const evidenceBank: Schema<"EvidenceExampleList"> = {
  examples: [
    {
      id: "01a0301d-aa10-7000-8f3e-0000000000e1",
      title:
        "Duplicate settlement orders at Northgate after the scheduler re-ran a weekend's jobs",
      competency: longCompetency,
      situation:
        "1,400 settlement jobs re-ran over a bank holiday weekend because a cron expression was evaluated in the wrong time zone.",
      task: "I was second on call and the first responder had been paged into another incident.",
      action:
        "I stopped the scheduler, wrote a reversal script against the ledger's idempotency keys, and ran it in batches of fifty with a human check between each.",
      result:
        "Reversed 1,382 duplicates before Monday's cut-off; the other eighteen were refunded by hand.",
      draft: false,
      created_at: "2026-11-02T09:00:00Z",
      updated_at: "2026-11-04T09:00:00Z",
    },
  ],
};

const interview: Schema<"InterviewSession"> = {
  id: SESSION_ID,
  mode: "practice",
  state: "review_ready",
  config: {
    discipline: "software-engineering",
    role: "rl_swe",
    shape: "shape_technical",
    minutes: 40,
    persona: "per_ravi",
  },
  recording_preference: "audio_and_transcript",
  consent_version: "1.0.0",
  adjustments: { captions: true, push_to_talk: false, extra_time: true },
  cursor: { connection_epoch: 1, accepted_sequence: 42 },
  seal: {
    sealed_at: "2026-11-20T10:41:00Z",
    media_status: "finalized",
    warnings: [],
    sealed_by: "candidate",
  },
  created_at: "2026-11-20T10:00:00Z",
};

/** The same session as each screen expects to find it. */
export function interviewIn(state: string): Schema<"InterviewSession"> {
  const session: Schema<"InterviewSession"> = { ...interview, state };
  // A session that has not sealed has no seal, and one that has not started
  // has no cursor either.
  if (state === "ready" || state === "in_progress") {
    delete session.seal;
  }
  if (state === "ready") {
    delete session.cursor;
  }
  return session;
}

export const sessions = {
  sessions: [interview, interviewIn("evaluating")],
};

const quote =
  "I stopped the scheduler, then wrote a reversal script keyed on the ledger's idempotency tokens and ran it in batches of fifty, checking each batch by hand against the bank statement before the next";

export const results: Schema<"EvaluationResultView"> = {
  session_id: SESSION_ID,
  rubric: {
    reference: "rubric/software-engineering/backend",
    version: "2.3.0",
    digest: "sha256:4f1c",
  },
  aggregation_version: "1",
  extraction_version: "1",
  model_version: "m-1",
  policy_version: "1",
  competencies: [
    {
      competency_id: "comp_debugging",
      status: "assessed",
      confidence: "medium",
      evidence_ids: ["ev1", "ev2"],
      band: "solid",
      band_source: "rubric",
      band_basis:
        "Described a structured containment and reversal with a named verification step at each stage.",
      criteria: [
        {
          criterion_id: "crit_containment",
          status: "demonstrated",
          band: "solid",
          supporting_evidence_ids: ["ev1"],
          limiting_evidence_ids: [],
          basis: "Stopped the source of harm before repairing it.",
          higher_anchor_gap:
            "A strong answer also says how recurrence was prevented, not only how the damage was undone.",
        },
      ],
      unresolved_questions: [
        "Whether the reversal script was reviewed by anybody else before it ran against production.",
      ],
      evidence_count: 2,
      supporting: 1,
      contradictory: 0,
      unverified: 1,
      gaps: 0,
      reason_codes: [],
    },
    {
      competency_id: "comp_design",
      status: "unassessed",
      confidence: "not_assessable",
      evidence_ids: [],
      evidence_count: 0,
      supporting: 0,
      contradictory: 0,
      unverified: 0,
      gaps: 0,
      reason_codes: ["not_reached"],
    },
  ],
  coverage: {
    reached: ["comp_debugging"],
    not_reached: ["comp_design"],
    items: [
      {
        competency_id: "comp_design",
        status: "unreached",
        reason: "time_expired",
        explanation:
          "The interview ran out of time before the design questions were asked.",
      },
    ],
  },
  evidence: [
    {
      id: "ev1",
      competency_id: "comp_debugging",
      kind: "supporting",
      quote,
      segment_sequence: 12,
      start_ms: 64_000,
      end_ms: 91_000,
    },
    {
      id: "ev2",
      competency_id: "comp_debugging",
      kind: "claim_unverified",
      quote:
        "https://status.example.com/incidents/settlement-scheduler-duplicate-orders-bank-holiday-weekend-postmortem",
      segment_sequence: 14,
      start_ms: 95_000,
      end_ms: 99_000,
    },
  ],
  contradictions: [],
  framing: {
    unverified:
      "These are claims the interview could not check. They are not counted against you.",
    contradictions: "",
    confidence:
      "Confidence describes how much evidence there was, not how good the answer was.",
  },
  delivery: {
    status: "assessable",
    warnings: [],
    note: "Delivery is measured against your own baseline, never against other people.",
  },
  omissions: [],
  covered_competencies: 1,
  total_competencies: 2,
  result_digest: "sha256:aa",
  warnings: [],
  created_at: "2026-11-20T10:44:00Z",
};

export const review: Schema<"ReviewView"> = {
  session_id: SESSION_ID,
  coaching_version: "1",
  coaching_available: true,
  answers: [
    {
      sequence: 12,
      strengths: [
        {
          statement: "You contained the problem before you repaired it.",
          quote,
        },
      ],
      gaps: [
        {
          statement:
            "You did not say how you made sure it could not happen again.",
          quote: "and then we went back to normal",
        },
      ],
      rewrite: [
        { kind: "quote", text: quote },
        {
          kind: "placeholder",
          text: "[say what you changed so it could not recur]",
        },
      ],
      rewrite_source: "floor",
    },
  ],
};

export const transcript: Schema<"TranscriptView"> = {
  segments: [
    {
      epoch: 1,
      sequence: 11,
      type: "transcript.segment.final",
      speaker: "interviewer",
      text: "Tell me about an incident where you had to act before you fully understood the cause.",
      start_ms: 58_000,
      end_ms: 63_000,
      confidence: 0.98,
      superseded: false,
    },
    {
      epoch: 1,
      sequence: 12,
      type: "transcript.segment.final",
      speaker: "candidate",
      text: quote,
      start_ms: 64_000,
      end_ms: 91_000,
      confidence: 0.91,
      superseded: false,
    },
  ],
  orphan_corrections: [],
};

export const recording: Schema<"RecordingView"> = {
  session_id: SESSION_ID,
  status: "not_recorded",
  note: "This session kept the transcript only.",
  tracks: [],
};

export const delivery: Schema<"DeliveryView"> = {
  session_id: SESSION_ID,
  status: "not_assessable",
  warnings: ["audio_missing"],
  note: "Delivery could not be measured for this session because no audio was kept.",
  calculation_version: "1",
  policy_version: "1",
  analysis: {},
  created_at: "2026-11-20T10:44:00Z",
};

export const confidence: Schema<"SessionConfidence"> = {
  before: { rating: 2, reported_at: "2026-11-20T09:58:00Z" },
  after: { rating: 4, reported_at: "2026-11-20T10:42:00Z" },
};

export const deliveryBaseline: Schema<"DeliveryBaseline"> = {
  baseline_version: "1",
  sessions_measured: 1,
  minimum_sessions: 3,
  ready: false,
  ranges: {},
  note: "Two more sessions with audio and your own baseline is ready.",
};

export const goals: Schema<"GoalList"> = {
  goals: [
    {
      goal: {
        id: "01a0301d-aa10-7000-8f3e-0000000000c1",
        origin: "competency",
        subject: "competency",
        subject_id: "comp_debugging",
        target_band: "strong",
        rubric_reference: "rubric/software-engineering/backend",
        bands: ["emerging", "developing", "solid", "strong"],
        status: "active",
        created_at: "2026-11-21T09:00:00Z",
      },
      state: "in_progress",
      current_band: "solid",
      observed_at: "2026-11-20T10:44:00Z",
      milestones: [],
    },
  ],
};

export const cadence: Schema<"PracticeCadence"> = {
  run: 3,
  longest_run: 5,
  weeks_practised: 7,
  active_this_week: true,
  resting: false,
  last_practised_at: "2026-11-20T10:41:00Z",
  last_seven_days: ["2026-11-20"],
  as_of: "2026-11-21",
};

export const requirements: Schema<"PersonalRequirementList"> = {
  requirements: [
    {
      id: "01a0301d-aa10-7000-8f3e-0000000000b1",
      intent:
        "Explain a trade-off between consistency and availability using an example from my own settlement platform",
      status: "active",
      version: 2,
      criteria: [],
      created_at: "2026-11-10T09:00:00Z",
    },
  ],
};

export const suggestions: Schema<"PracticeSuggestions"> = {
  personalisation_enabled: true,
  requirements: [
    {
      requirement_id: "01a0301d-aa10-7000-8f3e-0000000000b1",
      intent:
        "Explain a trade-off between consistency and availability using an example from my own settlement platform",
      version: 2,
      reason: "untried",
      because: "No session has asked for this yet.",
      drills: [],
      sessions: 0,
    },
  ],
};

export const readiness: Schema<"ReadinessByRole"> = { roles: [] };

export const skills: Schema<"SkillHistory"> = { competencies: [] };

export const history: Schema<"PracticeHistory"> = {
  exported_at: "2026-11-21T09:00:00Z",
  personalisation_enabled: true,
  requirements: [],
  criteria_versions: [],
  outcomes: [],
  self_reports: [],
  observations: [],
};

export const dataRequests: Schema<"DataRequestList"> = { requests: [] };

/**
 * Every GET a candidate surface makes, by path below /api/v1. A request for
 * anything else is answered 404, which a screen draws as its own error state;
 * the test asserts no such request happened, so a screen that starts calling
 * something new fails here until it is given a fixture.
 */
export const responses: Record<string, unknown> = {
  "/me": me,
  "/me/sessions": sessions,
  "/me/memberships": { memberships: [] },
  "/me/profile": profile,
  "/me/documents": documents,
  "/me/evidence-bank": evidenceBank,
  "/me/goals": goals,
  "/me/practice/cadence": cadence,
  "/me/practice/history": history,
  "/me/practice/suggestions": suggestions,
  "/me/progression/readiness": readiness,
  "/me/progression/skills": skills,
  "/me/requirements": requirements,
  "/me/data-requests": dataRequests,
  "/me/delivery-baseline": deliveryBaseline,
  "/catalog/disciplines": disciplines,
  "/catalog/roles": roles,
  "/catalog/interview-shapes": shapes,
  "/catalog/personas": personas,
  "/catalog/drills": drills,
  "/interviews/practice-consent": consent,
  "/me/practice/requirement-metrics": { metrics: [] },
  "/me/documents/01a0301d-aa10-7000-8f3e-0000000000d1/facts": { facts: [] },
  [`/interviews/${SESSION_ID}/requirement-outcomes`]: { outcomes: [] },
  [`/interviews/${SESSION_ID}/results`]: results,
  [`/interviews/${SESSION_ID}/review`]: review,
  [`/interviews/${SESSION_ID}/transcript`]: transcript,
  [`/interviews/${SESSION_ID}/recording`]: recording,
  [`/interviews/${SESSION_ID}/delivery`]: delivery,
  [`/interviews/${SESSION_ID}/confidence`]: confidence,
};
