import { render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import { ReceiptScreen } from "./ReceiptScreen";
import * as api from "./api";

vi.mock("./api");

/**
 * The screening receipt, from screens/candidate-session-complete.html's
 * screen state, with one departure the prototype could not know about: what
 * a candidate sees of their result is the campaign's jurisdiction
 * determination's to decide (ADR-0020), and the server has already filtered
 * it. The screen renders exactly the level it is given, says which level that
 * is, and never shows coaching, a recommendation or anything the response
 * does not carry.
 */

const sessionId = "00000000-0000-7000-8000-0000000000aa";

const submitted: api.ScreeningSessionView = {
  session_id: sessionId,
  campaign_id: "00000000-0000-7000-8000-00000000c123",
  state: "evaluating",
  employer: "Northwind Health",
  role: "Registered Nurse",
};

function renderScreen() {
  return render(<ReceiptScreen sessionId={sessionId} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.resetAllMocks();
});

describe("ReceiptScreen", () => {
  it("confirms the submission, names who has it and quotes the reference", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockResolvedValue({
      status: "submitted",
      disclosure: "submission_only",
    });
    renderScreen();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /screening submitted/i,
      }),
    ).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(
      /submitted to northwind health/i,
    );
    expect(screen.getByText("Registered Nurse")).toBeInTheDocument();
    expect(screen.getByText(sessionId)).toBeInTheDocument();
    // A named person decides; the platform recommends nothing.
    expect(screen.getByText(/prepeet does not/i)).toBeInTheDocument();
    // The prototype's route to a copy of everything held, now real.
    expect(
      screen.getByRole("link", { name: /request your data/i }),
    ).toHaveAttribute("href", "/privacy/requests");
  });

  it("at submission only, shows no result and says why", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockResolvedValue({
      status: "submitted",
      disclosure: "submission_only",
    });
    renderScreen();

    expect(
      await screen.findByRole("heading", { name: /why there is no result/i }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: /your evidence/i }),
    ).not.toBeInTheDocument();
  });

  it("at completion status, says how far it got and nothing more", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockResolvedValue({
      status: "evaluated",
      disclosure: "completion_status",
    });
    renderScreen();

    expect(
      await screen.findByText(/your interview has been evaluated/i),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: /your evidence/i }),
    ).not.toBeInTheDocument();
  });

  it("with evidence but no band, shows the candidate's own words and never a band", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockResolvedValue({
      status: "evaluated",
      disclosure: "evidence_without_band",
      coverage: { covered: 2, total: 3 },
      competencies: [
        // A band at this level would be a server fault; the screen still
        // withholds it, so one wrong field is not a disclosure.
        {
          competency_id: "patient-safety",
          status: "assessed",
          evidence_count: 2,
          band: "strong",
        },
        {
          competency_id: "escalation",
          status: "insufficient_evidence",
          evidence_count: 0,
        },
      ],
      evidence: [
        {
          competency_id: "patient-safety",
          quote: "I stopped the infusion and called the registrar.",
          disposition: "supporting",
        },
      ],
    });
    renderScreen();

    const evidence = await screen.findByRole("region", {
      name: /your evidence/i,
    });
    expect(within(evidence).getByText(/2 of 3/)).toBeInTheDocument();
    expect(within(evidence).getByText("Patient safety")).toBeInTheDocument();
    expect(
      within(evidence).getByText(/i stopped the infusion/i),
    ).toBeInTheDocument();
    expect(
      within(evidence).getByText(/not enough evidence/i),
    ).toBeInTheDocument();
    expect(screen.queryByText(/band/i)).not.toBeInTheDocument();
  });

  it("at full evaluation, adds the band beside each assessed competency", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockResolvedValue({
      status: "evaluated",
      disclosure: "full_evaluation",
      coverage: { covered: 1, total: 1 },
      competencies: [
        {
          competency_id: "patient-safety",
          status: "assessed",
          evidence_count: 2,
          band: "strong",
        },
      ],
      evidence: [],
    });
    renderScreen();

    const evidence = await screen.findByRole("region", {
      name: /your evidence/i,
    });
    expect(within(evidence).getByText(/band: strong/i)).toBeInTheDocument();
  });

  it("names the level that was applied, so the candidate knows why they see what they see", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockResolvedValue({
      status: "completed",
      disclosure: "completion_status",
    });
    renderScreen();
    expect(
      await screen.findByText(/rules that apply to this role/i),
    ).toBeInTheDocument();
  });

  it("an interview not yet submitted points back to where it can be taken", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue({
      ...submitted,
      state: "ready",
    });
    renderScreen();

    expect(
      await screen.findByRole("heading", { name: /not been submitted/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /go to your interview/i }),
    ).toHaveAttribute("href", `/screening/session/${sessionId}/prepare`);
    expect(api.fetchScreeningResult).not.toHaveBeenCalled();
  });

  it("a processing failure says it was not the candidate's doing and gives a reference", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue({
      ...submitted,
      state: "finalization_failed",
      failure_code: "TRANSCRIPT_UNSEALED",
    });
    renderScreen();

    expect(
      await screen.findByText(/nothing you did caused this/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/TRANSCRIPT_UNSEALED/)).toBeInTheDocument();
  });

  it("a result that cannot be read still confirms the submission", async () => {
    vi.mocked(api.getScreeningSession).mockResolvedValue(submitted);
    vi.mocked(api.fetchScreeningResult).mockRejectedValue(
      new ApiError({ status: 500, message: "x", requestId: "req-3" }),
    );
    renderScreen();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /screening submitted/i,
      }),
    ).toBeInTheDocument();
    expect(await screen.findByText(/req-3/)).toBeInTheDocument();
  });

  it.each([
    [404, /no interview here/i],
    [401, /sign in to continue/i],
  ])("a %i on the session has its own outcome", async (status, heading) => {
    vi.mocked(api.getScreeningSession).mockRejectedValue(
      new ApiError({ status, message: "x" }),
    );
    renderScreen();
    expect(
      await screen.findByRole("heading", { name: heading }),
    ).toBeInTheDocument();
  });

  it("names any other failure with a reference", async () => {
    vi.mocked(api.getScreeningSession).mockRejectedValue(
      new ApiError({ status: 500, message: "x", requestId: "req-8" }),
    );
    renderScreen();
    expect(await screen.findByText(/req-8/)).toBeInTheDocument();
  });
});
