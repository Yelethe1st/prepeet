import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import { ConsentScreen } from "./ConsentScreen";
import * as api from "./api";

vi.mock("./api");

/**
 * The consent screen (SCR-02), built from the campaign's pinned disclosure.
 * What is tested is what the gate on the server relies on the screen to get
 * right, and what it must never do: every word comes from the disclosure;
 * required and optional are told apart; nothing is pre-ticked; an optional
 * purpose refused does not block; a required one unticked stops the start
 * here and names itself; and the version and digest sent are the ones read.
 */

const campaign = "00000000-0000-7000-8000-00000000c123";
const digest = `sha256:${"b".repeat(64)}`;

const disclosure: api.Disclosure = {
  employer: "Northwind Health",
  role: "Registered Nurse",
  version: "1.2.0",
  digest,
  sections: [
    { area: "employer", text: "Northwind Health is running this screening." },
    { area: "retention", text: "Kept for eighteen months, then deleted." },
    {
      area: "human_decision_ownership",
      text: "A named reviewer decides. Prepeet does not.",
    },
  ],
  purposes: [
    {
      name: "interview",
      statement: "I agree to this interview being recorded and reviewed.",
      required: true,
    },
    {
      name: "model_improvement",
      statement: "Prepeet may use my answers to improve its models.",
      required: false,
    },
  ],
};

function renderScreen() {
  return render(<ConsentScreen campaignId={campaign} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.resetAllMocks();
});

describe("ConsentScreen", () => {
  it("shows every section in the employer's words, in order", async () => {
    vi.mocked(api.fetchDisclosure).mockResolvedValue(disclosure);
    renderScreen();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: /northwind health/i,
      }),
    ).toBeInTheDocument();
    const headings = screen
      .getAllByRole("heading", { level: 3 })
      .map((heading) => heading.textContent);
    expect(headings).toEqual([
      "Who is asking",
      "How long it is kept",
      "Who decides",
    ]);
    expect(
      screen.getByText("Kept for eighteen months, then deleted."),
    ).toBeInTheDocument();
    expect(screen.getByText(/version 1\.2\.0/i)).toBeInTheDocument();
    expect(api.fetchDisclosure).toHaveBeenCalledWith(campaign);
  });

  it("asks each purpose in its own statement, unticked, marked required or optional", async () => {
    vi.mocked(api.fetchDisclosure).mockResolvedValue(disclosure);
    renderScreen();

    const interview = await screen.findByRole("checkbox", {
      name: /recorded and reviewed.*required/i,
    });
    const improve = screen.getByRole("checkbox", {
      name: /improve its models.*optional/i,
    });
    // Nothing pre-ticked: a box ticked for the candidate is not their answer.
    expect(interview).not.toBeChecked();
    expect(improve).not.toBeChecked();
  });

  it("stops the start here when a required consent is unticked, and names it", async () => {
    vi.mocked(api.fetchDisclosure).mockResolvedValue(disclosure);
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /give consent and continue/i }),
    );

    expect(api.startScreening).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(
      /cannot go ahead without/i,
    );
    expect(
      screen.getByRole("checkbox", { name: /recorded and reviewed/i }),
    ).toHaveFocus();
  });

  it("starts with an explicit answer to every purpose and the version and digest read", async () => {
    vi.mocked(api.fetchDisclosure).mockResolvedValue(disclosure);
    vi.mocked(api.startScreening).mockResolvedValue({
      session_id: "00000000-0000-7000-8000-0000000000aa",
      state: "composing",
    });
    renderScreen();

    await userEvent.click(
      await screen.findByRole("checkbox", { name: /recorded and reviewed/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /give consent and continue/i }),
    );

    // The optional purpose, left unticked, is sent as a refusal: an explicit
    // no is recorded rather than silence the reader has to interpret.
    await waitFor(() =>
      expect(api.startScreening).toHaveBeenCalledWith({
        campaign_id: campaign,
        disclosure_version: "1.2.0",
        disclosure_digest: digest,
        consents: [
          { purpose: "interview", granted: true },
          { purpose: "model_improvement", granted: false },
        ],
      }),
    );
    expect(
      await screen.findByRole("heading", { name: /your consent is recorded/i }),
    ).toBeInTheDocument();
    expect(screen.getByText(/0000000000aa/)).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /prepare for the interview/i }),
    ).toHaveAttribute(
      "href",
      "/screening/session/00000000-0000-7000-8000-0000000000aa/prepare",
    );
  });

  it("shows the server's refusal beside the consents", async () => {
    vi.mocked(api.fetchDisclosure).mockResolvedValue(disclosure);
    vi.mocked(api.startScreening).mockRejectedValue(
      new ApiError({
        status: 400,
        code: "VALIDATION_FAILED",
        message: "x",
        fieldErrors: {
          consents:
            "This interview cannot go ahead without the consents it marks as required.",
        },
      }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("checkbox", { name: /recorded and reviewed/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /give consent and continue/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /marks as required/i,
    );
  });

  it("reloads the disclosure when it changed under the candidate, and clears their answers", async () => {
    vi.mocked(api.fetchDisclosure)
      .mockResolvedValueOnce(disclosure)
      .mockResolvedValue({ ...disclosure, version: "1.3.0" });
    vi.mocked(api.startScreening).mockRejectedValue(
      new ApiError({
        status: 400,
        code: "VALIDATION_FAILED",
        message: "x",
        fieldErrors: {
          disclosure_digest:
            "This is not the disclosure this campaign shows. Reload it, read it, and answer again.",
        },
      }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("checkbox", { name: /recorded and reviewed/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /give consent and continue/i }),
    );

    expect(await screen.findByText(/version 1\.3\.0/i)).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(
      /read it, and answer again/i,
    );
    // Answers given to the old words are not carried over to the new ones.
    expect(
      screen.getByRole("checkbox", { name: /recorded and reviewed/i }),
    ).not.toBeChecked();
  });

  it.each([
    [401, "", /sign in to continue/i],
    [404, "NOT_FOUND", /no invitation to this interview/i],
    [409, "CAMPAIGN_NOT_OPEN", /not taking interviews/i],
  ])(
    "a %i on reading the disclosure has its own outcome",
    async (status, code, heading) => {
      vi.mocked(api.fetchDisclosure).mockRejectedValue(
        new ApiError({ status, code, message: "x" }),
      );
      renderScreen();
      expect(
        await screen.findByRole("heading", { name: heading }),
      ).toBeInTheDocument();
    },
  );

  it("names any other failure to load with a reference and a retry", async () => {
    vi.mocked(api.fetchDisclosure).mockRejectedValue(
      new ApiError({ status: 500, message: "x", requestId: "req-7" }),
    );
    renderScreen();
    expect(await screen.findByText(/req-7/)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /try again/i }),
    ).toBeInTheDocument();
  });

  it("says when the interview was already taken", async () => {
    vi.mocked(api.fetchDisclosure).mockResolvedValue(disclosure);
    vi.mocked(api.startScreening).mockRejectedValue(
      new ApiError({
        status: 409,
        code: "RE_INVITATION_REQUIRED",
        message:
          "You have already taken this interview. Starting again needs the employer to re-invite you.",
      }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("checkbox", { name: /recorded and reviewed/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /give consent and continue/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /already taken this interview/i,
    );
  });
});
