import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { QueryProvider } from "@/lib/api/QueryProvider";

import * as api from "./api";
import type { ImprovementConsent } from "./api";
import { ImprovementConsents } from "./ImprovementConsents";

vi.mock("./api");

/**
 * SEC-04: where the prepare screen's promise is kept. "You can change your
 * mind for past sessions at any time in privacy settings" means a person can
 * see each session they let Prepeet learn from, withdraw it, and be told in
 * words what that stopped and what it kept.
 */

const SESSION = "00000000-0000-7000-8000-0000000000c5";

function consent(
  overrides: Partial<ImprovementConsent> = {},
): ImprovementConsent {
  return {
    session_id: SESSION,
    permitted: true,
    consent_version: "1.0.0",
    given_at: "2026-12-01T09:00:00Z",
    ...overrides,
  };
}

function renderSection() {
  return render(<ImprovementConsents />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(api.listImprovementConsents).mockReset();
  vi.mocked(api.withdrawImprovementConsent).mockReset();
});

describe("the improvement consents", () => {
  it("lists each session the person let Prepeet learn from, with a way to withdraw", async () => {
    vi.mocked(api.listImprovementConsents).mockResolvedValue([consent()]);
    renderSection();

    expect(
      await screen.findByRole("heading", {
        level: 2,
        name: "Improving Prepeet with your practice",
      }),
    ).toBeInTheDocument();
    const item = await screen.findByTestId(`consent-${SESSION}`);
    expect(
      within(item).getByText("Practice session from 1 December"),
    ).toBeInTheDocument();
    expect(within(item).getByText("Allowed")).toBeInTheDocument();
    expect(
      within(item).getByRole("button", { name: "Withdraw for this session" }),
    ).toBeInTheDocument();
    expect(document.body.textContent).not.toContain("—");
  });

  it("withdraws, then says what that stopped and what it kept", async () => {
    const user = userEvent.setup();
    vi.mocked(api.listImprovementConsents)
      .mockResolvedValueOnce([consent()])
      .mockResolvedValue([
        consent({ permitted: false, withdrawn_at: "2026-12-04T09:00:00Z" }),
      ]);
    vi.mocked(api.withdrawImprovementConsent).mockResolvedValue({
      consent: consent({
        permitted: false,
        withdrawn_at: "2026-12-04T09:00:00Z",
      }),
      stopped: "This session will not be used to improve Prepeet from now on.",
      retained: "The session itself is unchanged.",
    });
    renderSection();

    await user.click(
      await screen.findByRole("button", { name: "Withdraw for this session" }),
    );

    expect(vi.mocked(api.withdrawImprovementConsent)).toHaveBeenCalledWith(
      SESSION,
    );
    const told = await screen.findByRole("status");
    expect(told).toHaveTextContent(
      "This session will not be used to improve Prepeet from now on.",
    );
    expect(told).toHaveTextContent("The session itself is unchanged.");
    await waitFor(() =>
      expect(screen.getByText("Withdrawn 4 December")).toBeInTheDocument(),
    );
    expect(
      screen.queryByRole("button", { name: "Withdraw for this session" }),
    ).not.toBeInTheDocument();
  });

  it("still names a consent whose dates the answer left out", async () => {
    // Both dates are optional in the contract; the row still says what it is.
    const undated = consent({ permitted: false });
    delete undated.given_at;
    vi.mocked(api.listImprovementConsents).mockResolvedValue([undated]);
    renderSection();

    const item = await screen.findByTestId(`consent-${SESSION}`);
    expect(within(item).getByText("Practice session")).toBeInTheDocument();
    expect(within(item).getByText("Withdrawn")).toBeInTheDocument();
  });

  it("says plainly when nothing was ever allowed", async () => {
    vi.mocked(api.listImprovementConsents).mockResolvedValue([]);
    renderSection();

    expect(
      await screen.findByText(
        "You have not let any practice session be used to improve Prepeet. The prepare screen asks each time, and the answer is no unless you switch it on.",
      ),
    ).toBeInTheDocument();
  });

  it("says a withdrawal that failed changed nothing", async () => {
    const user = userEvent.setup();
    vi.mocked(api.listImprovementConsents).mockResolvedValue([consent()]);
    vi.mocked(api.withdrawImprovementConsent).mockRejectedValue(
      new Error("offline"),
    );
    renderSection();

    await user.click(
      await screen.findByRole("button", { name: "Withdraw for this session" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "That withdrawal did not go through, so nothing changed. Try again.",
    );
  });

  it("shows nothing to somebody with no practice consents to hold", async () => {
    // A screening-only candidate reads this page too and holds no practice
    // capability; the section is not theirs, so it is absent, not an error.
    vi.mocked(api.listImprovementConsents).mockRejectedValue(
      new ApiError({ status: 403, code: "FORBIDDEN", message: "no" }),
    );
    const { container } = renderSection();

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});
