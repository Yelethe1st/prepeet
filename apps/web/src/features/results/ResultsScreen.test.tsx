import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import * as replay from "@/lib/api/recording";

import { ResultsScreen } from "./ResultsScreen";
import * as api from "./api";
import type { EvaluationResult, TranscriptView } from "./api";

vi.mock("./api");
vi.mock("@/lib/api/recording");

/**
 * PRC-01 from the outside: every score expands to the exact sentences that
 * produced it, insufficient reads as insufficient and never as a low band,
 * evidence timestamps jump focus into the transcript by keyboard, the
 * server's framing copy is shown, and no numeric score exists anywhere
 * (ADR-0015: qualitative only until calibration).
 */

const result: EvaluationResult = {
  session_id: "00000000-0000-7000-8000-0000000000e1",
  rubric: {
    reference: "rubric/practice-default",
    version: "1.1.0",
    digest: "sha256:abc",
  },
  aggregation_version: "aggregate-1",
  extraction_version: "evidence-1",
  model_version: "none",
  policy_version: "none",
  competencies: [
    {
      competency_id: "systems-design",
      status: "assessed",
      confidence: "high",
      band: "strong",
      evidence_count: 4,
      supporting: 4,
      contradictory: 0,
      unverified: 0,
      gaps: 0,
      evidence_ids: ["sp-1", "sp-2", "sp-3", "sp-4"],
      reason_codes: [],
      band_source: "aggregate-1",
    },
    {
      competency_id: "debugging",
      status: "unassessed",
      confidence: "not_assessable",
      evidence_count: 1,
      supporting: 1,
      contradictory: 0,
      unverified: 0,
      gaps: 0,
      evidence_ids: ["sp-5"],
      reason_codes: ["INSUFFICIENT_EVIDENCE"],
    },
    {
      competency_id: "prioritisation",
      status: "unassessed",
      confidence: "not_assessable",
      evidence_count: 0,
      supporting: 0,
      contradictory: 0,
      unverified: 0,
      gaps: 0,
      evidence_ids: [],
      reason_codes: ["NOT_DISCUSSED"],
    },
  ],
  evidence: [
    {
      id: "sp-1",
      competency_id: "systems-design",
      kind: "supporting",
      quote: "We sharded the checkout by region and latency fell 40 percent.",
      segment_sequence: 3,
      start_ms: 61_000,
      end_ms: 68_000,
    },
    {
      id: "sp-5",
      competency_id: "debugging",
      kind: "claim_unverified",
      quote: "I usually find the root cause quickly.",
      segment_sequence: 5,
      start_ms: 130_000,
      end_ms: 133_000,
    },
  ],
  contradictions: [
    {
      topic: ["payments", "team"],
      side_a: {
        segment_sequence: 3,
        quote: "I led the payments migration team of 5 engineers.",
        start_ms: 61_000,
        end_ms: 64_000,
      },
      side_b: {
        segment_sequence: 5,
        quote: "The payments migration team I led was 12 people.",
        start_ms: 130_000,
        end_ms: 133_000,
      },
    },
  ],
  framing: {
    unverified:
      "Unverified means nobody checked this claim during the session. It does not mean the claim is untrue.",
    contradictions:
      "These statements appear to conflict. Treat this as something to ask about, not as a conclusion about the person.",
    confidence:
      "Confidence describes how much verifiable evidence this session produced for each competency. It is not a prediction of performance in any role.",
  },
  coverage: {
    reached: ["debugging", "systems-design"],
    not_reached: ["prioritisation"],
  },
  omissions: [
    {
      stage: "articulation",
      reason: "BUDGET_EXHAUSTED",
      retryable: false,
      note: "Delivery measurement is not part of this session's evaluation. Your results above are complete and unaffected.",
    },
  ],
  delivery: { status: "pending", warnings: [], note: "" },
  covered_competencies: 2,
  total_competencies: 3,
  result_digest: "sha256:def",
  warnings: [],
  created_at: "2026-08-26T19:15:00Z",
};

const transcript: TranscriptView = {
  segments: [
    {
      epoch: 1,
      sequence: 2,
      type: "transcript.segment.final",
      speaker: "interviewer",
      text: "Tell me about a systems design decision you made.",
      start_ms: 55_000,
      end_ms: 60_000,
      confidence: 0.99,
      superseded: false,
    },
    {
      epoch: 1,
      sequence: 3,
      type: "transcript.segment.final",
      speaker: "candidate",
      text: "We sharded the checkout by region and latency fell 40 percent. I led the payments migration team of 5 engineers.",
      start_ms: 61_000,
      end_ms: 70_000,
      confidence: 0.95,
      superseded: false,
    },
    {
      epoch: 1,
      sequence: 5,
      type: "transcript.segment.final",
      speaker: "candidate",
      text: "I usually find the root cause quickly. The payments migration team I led was 12 people.",
      start_ms: 130_000,
      end_ms: 140_000,
      confidence: 0.92,
      superseded: false,
    },
  ],
  orphan_corrections: [],
};

const recording = {
  session_id: "00000000-0000-7000-8000-0000000000e1",
  status: "available" as const,
  note: "This is your own recording of this session.",
  tracks: [
    {
      track: "candidate" as const,
      url: "https://store.example/candidate.webm?sig=1",
      expires_at: "2026-09-10T10:00:00Z",
      media_type: "audio/webm",
      size_bytes: 240_000,
    },
  ],
};

function renderResults(overrides: Partial<typeof result> = {}) {
  vi.mocked(api.getResults).mockResolvedValue({ ...result, ...overrides });
  vi.mocked(api.getTranscript).mockResolvedValue(transcript);
  vi.mocked(replay.getRecording).mockResolvedValue(recording);
  return render(
    <ResultsScreen sessionId="00000000-0000-7000-8000-0000000000e1" />,
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    },
  );
}

afterEach(() => {
  vi.mocked(api.getResults).mockReset();
  vi.mocked(api.getTranscript).mockReset();
  vi.mocked(replay.getRecording).mockReset();
});

describe("the outcome", () => {
  it("shows bands and confidence with the server's framing, and no numeric score anywhere", async () => {
    renderResults();

    expect(
      await screen.findByRole("heading", { name: /outcome/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/not a prediction of performance/i),
    ).toBeInTheDocument();

    const assessed = screen.getByTestId("competency-systems-design");
    expect(within(assessed).getByText(/strong/i)).toBeInTheDocument();
    expect(within(assessed).getByText(/high confidence/i)).toBeInTheDocument();

    // ADR-0015: nothing numeric-looking, no "out of 100", no percentage
    // score. The deliberate deviation from the prototype's score ring.
    expect(screen.queryByText(/out of 100/i)).not.toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/\d+\s*\/\s*100/);
  });

  it("renders insufficient as its own outcome, never as a low band", async () => {
    renderResults();

    const thin = await screen.findByTestId("competency-debugging");
    expect(
      within(thin).getByText("Debugging: insufficient evidence"),
    ).toBeInTheDocument();
    expect(within(thin).getByText(/not a verdict on you/i)).toBeInTheDocument();
    expect(within(thin).queryByText(/developing/i)).not.toBeInTheDocument();

    // Never reached is its own reason, distinct from thin.
    const silent = screen.getByTestId("competency-prioritisation");
    expect(within(silent).getByText(/never came up/i)).toBeInTheDocument();
  });

  it("says why a competency was not reached, not only that it was not", async () => {
    // A list of names is the bare-fraction problem one step along. It hands
    // the reader a gap and no cause, and the cause somebody supplies about
    // their own practice interview is not a kind one - they assume they
    // failed to bring it up. "The interview reached its time limit" is a fact
    // about an interview and reads as one.
    renderResults({
      coverage: {
        reached: ["systems-design"],
        not_reached: ["prioritisation"],
        items: [
          { competency_id: "systems-design", status: "response_received" },
          {
            competency_id: "prioritisation",
            status: "unreached",
            reason: "time_expired",
            explanation:
              "The interview reached its time limit before this topic came up.",
          },
        ],
      },
    });

    const gaps = await screen.findByLabelText(/coverage and gaps/i);
    expect(
      within(gaps).getByText(
        /reached its time limit before this topic came up/i,
      ),
    ).toBeInTheDocument();
  });

  it("an interview from before the ledger says the reason is unavailable", async () => {
    // Inventing one would be worse than saying so: the candidate would read
    // it as fact about an interview nobody recorded a reason for.
    renderResults();

    const gaps = await screen.findByLabelText(/coverage and gaps/i);
    expect(
      within(gaps).getByText(/ran before the system recorded why/i),
    ).toBeInTheDocument();
  });
});

describe("the evidence", () => {
  it("expands a competency to the exact sentences that produced it", async () => {
    renderResults();
    const user = userEvent.setup();

    const toggle = await screen.findByRole("button", {
      name: /evidence for systems design/i,
    });
    await user.click(toggle);

    expect(
      screen.getByText(
        "We sharded the checkout by region and latency fell 40 percent.",
      ),
    ).toBeInTheDocument();
  });

  it("jumps focus to the transcript segment from an evidence timestamp, by keyboard", async () => {
    renderResults();
    const user = userEvent.setup();

    const accordion = (
      await screen.findByRole("button", {
        name: /evidence for systems design/i,
      })
    ).closest("div");
    await user.click(
      screen.getByRole("button", { name: /evidence for systems design/i }),
    );
    const jump = within(accordion as HTMLElement).getByRole("button", {
      name: /01:01/i,
    });
    jump.focus();
    await user.keyboard("{Enter}");

    const segment = screen.getByTestId("segment-3");
    await waitFor(() => expect(segment).toHaveFocus());
  });

  it("shows both sides of a contradiction with timestamps and the neutral framing", async () => {
    renderResults();

    expect(
      await screen.findByText(/something to ask about, not as a conclusion/i),
    ).toBeInTheDocument();
    expect(
      screen.getByText("I led the payments migration team of 5 engineers."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("The payments migration team I led was 12 people."),
    ).toBeInTheDocument();
    expect(screen.getAllByText(/02:10/).length).toBeGreaterThan(0);
  });
});

describe("the waiting and failure states", () => {
  it("renders RESULT_NOT_READY as the processing state, not an error", async () => {
    vi.mocked(api.getResults).mockRejectedValue(
      new ApiError({
        status: 409,
        code: "RESULT_NOT_READY",
        message: "Evaluation has not finished for this session.",
      }),
    );
    vi.mocked(api.getTranscript).mockResolvedValue(transcript);
    render(<ResultsScreen sessionId="00000000-0000-7000-8000-0000000000e1" />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    expect(
      await screen.findByText(/still being evaluated/i),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("renders a real failure as the error state with its reference", async () => {
    vi.mocked(api.getResults).mockRejectedValue(
      new ApiError({
        status: 500,
        code: "INTERNAL",
        message: "boom",
        requestId: "req_777",
      }),
    );
    vi.mocked(api.getTranscript).mockResolvedValue(transcript);
    render(<ResultsScreen sessionId="00000000-0000-7000-8000-0000000000e1" />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/req_777/);
  });
});

describe("what is not here", () => {
  it("shows the server's words for an omission, and the results still stand", async () => {
    renderResults();

    const omissions = await screen.findByTestId("omissions");
    expect(omissions).toHaveTextContent(/delivery measurement is not part/i);
    expect(omissions).toHaveTextContent(/complete and unaffected/i);
    // The competency results above are unaffected by the absence.
    expect(screen.getByTestId("competency-systems-design")).toHaveTextContent(
      /strong/i,
    );
  });

  it("says nothing when nothing is missing", async () => {
    vi.mocked(api.getResults).mockResolvedValue({ ...result, omissions: [] });
    vi.mocked(api.getTranscript).mockResolvedValue(transcript);
    render(<ResultsScreen sessionId="00000000-0000-7000-8000-0000000000e1" />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    await screen.findByRole("heading", { name: /outcome/i });
    expect(screen.queryByTestId("omissions")).not.toBeInTheDocument();
  });
});

/**
 * ADR-0022's half of the outcome screen: a band is a judgement against
 * published anchors, and what a practice candidate acts on is the gap to
 * the next one.
 *
 * The two failures these tests exist to catch are the same failure twice.
 * A result the arithmetic produced must not read like a judgement, and a
 * judgement must not read like a mark: the criteria are named states with
 * reasons, and any count of them would be the score the product refuses.
 */
const assessedCompetencies = result.competencies.map((competency) =>
  competency.competency_id === "systems-design"
    ? {
        ...competency,
        band_source: "assessor-model-1",
        band_basis: "Meets the strong anchor on two independent examples.",
        unresolved_questions: ["How was the failover tested?"],
        criteria: [
          {
            criterion_id: "tradeoffs",
            status: "demonstrated" as const,
            band: "strong",
            supporting_evidence_ids: ["sp-1", "sp-2"],
            limiting_evidence_ids: [],
            basis: "Compared two designs against latency and cost.",
            higher_anchor_gap: "No higher anchor exists.",
          },
          {
            criterion_id: "failure-modes",
            status: "partially_demonstrated" as const,
            band: "solid",
            supporting_evidence_ids: ["sp-3"],
            limiting_evidence_ids: ["sp-4"],
            basis: "Named failover but not how it was verified.",
            higher_anchor_gap: "Say how recovery was tested before release.",
          },
        ],
      }
    : competency,
);

describe("a failure that leaves the result intact", () => {
  it("offers a retry that asks again rather than reloading the page", async () => {
    vi.mocked(api.getResults).mockRejectedValue(
      new ApiError({ status: 500, message: "boom", requestId: "x" }),
    );
    vi.mocked(api.getTranscript).mockResolvedValue(transcript);
    vi.mocked(replay.getRecording).mockResolvedValue(recording);
    render(<ResultsScreen sessionId="00000000-0000-7000-8000-0000000000e1" />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    const retry = await screen.findByRole("button", { name: /try again/i });
    const before = vi.mocked(api.getResults).mock.calls.length;
    await userEvent.click(retry);

    await waitFor(() =>
      expect(vi.mocked(api.getResults).mock.calls.length).toBeGreaterThan(
        before,
      ),
    );
  });
});

describe("an assessed band", () => {
  it("shows what each criterion found and what would go further", async () => {
    renderResults({ competencies: assessedCompetencies });

    const criteria = await screen.findByTestId("criteria-systems-design");
    expect(
      within(criteria).getByTestId("criterion-tradeoffs"),
    ).toHaveTextContent("shown");
    const partial = within(criteria).getByTestId("criterion-failure-modes");
    expect(partial).toHaveTextContent("partly shown");
    expect(partial).toHaveTextContent(
      "Say how recovery was tested before release.",
    );
    expect(
      within(criteria).getByTestId("unresolved-question"),
    ).toHaveTextContent("How was the failover tested?");
    expect(screen.getByTestId("band-basis-systems-design")).toHaveTextContent(
      "Meets the strong anchor",
    );
  });

  it("says the bands were read from the answers rather than counted", async () => {
    renderResults({ competencies: assessedCompetencies });

    const provenance = await screen.findByTestId("band-provenance");
    expect(provenance).toHaveTextContent(/reading your answers/i);
  });

  it("says so plainly when arithmetic placed the bands instead", async () => {
    renderResults();

    const provenance = await screen.findByTestId("band-provenance");
    expect(provenance).toHaveTextContent(/how much of your evidence/i);
    expect(screen.queryByTestId("criteria-systems-design")).toBeNull();
  });

  it("keeps the findings on a competency the law lowered", async () => {
    renderResults({
      competencies: assessedCompetencies.map((competency) =>
        competency.competency_id === "systems-design"
          ? {
              ...competency,
              status: "unassessed" as const,
              band: undefined,
              band_source: undefined,
              confidence: "not_assessable" as const,
              reason_codes: ["SUFFICIENCY_NOT_MET"],
            }
          : competency,
      ),
    });

    const criteria = await screen.findByTestId("criteria-systems-design");
    expect(
      within(criteria).getByTestId("criterion-failure-modes"),
    ).toBeInTheDocument();
  });

  it("shows no number anywhere in a criterion finding", async () => {
    const { container } = renderResults({ competencies: assessedCompetencies });

    const criteria = await screen.findByTestId("criteria-systems-design");
    // A count of demonstrated criteria, a fraction, a percentage: each
    // would be the score ADR-0015 forbids, arriving by the side door.
    const heading = criteria.querySelector("h4")?.textContent ?? "";
    expect(heading).not.toMatch(/\d/);
    expect(container.textContent).not.toMatch(
      /\b\d+\s*(of|\/)\s*\d+\s*criteri/i,
    );
  });
});

/**
 * PRC-01's last open box: an evidence timestamp moves the recording to
 * the same moment it moves the transcript to.
 */
describe("replay", () => {
  it("moves the recording to the moment an evidence timestamp names", async () => {
    renderResults();

    const jump = await screen.findByRole("button", {
      name: /jump to 01:01 in the transcript/i,
    });
    const audio = screen.getByTestId("recording-candidate") as HTMLAudioElement;

    await userEvent.click(jump);

    expect(audio.currentTime).toBe(61);
  });

  it("keeps the outcome when the recording could not be loaded", async () => {
    vi.mocked(api.getResults).mockResolvedValue(result);
    vi.mocked(api.getTranscript).mockResolvedValue(transcript);
    vi.mocked(replay.getRecording).mockRejectedValue(new Error("expired"));
    render(<ResultsScreen sessionId="00000000-0000-7000-8000-0000000000e1" />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryProvider>{children}</QueryProvider>
      ),
    });

    expect(await screen.findByTestId("recording-unloaded")).toHaveTextContent(
      /complete and unaffected/i,
    );
    expect(screen.getByTestId("competency-systems-design")).toBeInTheDocument();
  });
});
