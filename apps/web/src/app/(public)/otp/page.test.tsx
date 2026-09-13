import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const push = vi.fn();
vi.mock("next/navigation", () => ({ useRouter: () => ({ push }) }));

const consumeOtp = vi.fn();
const requestTokenEmail = vi.fn();
vi.mock("@/lib/auth/api", () => ({
  consumeOtp: (...args: unknown[]) => consumeOtp(...args),
  requestTokenEmail: (...args: unknown[]) => requestTokenEmail(...args),
}));

import { ApiError } from "@/lib/api/client";
import { rememberSentEmail } from "@/features/auth/sentEmail";

import OtpPage from "./page";

/**
 * The one-time-code route: request, entry and trouble, decided by what this
 * tab remembers sending.
 */

beforeEach(() => {
  push.mockReset();
  consumeOtp.mockReset();
  requestTokenEmail.mockReset();
  sessionStorage.clear();
});

describe("OtpPage", () => {
  it("asks for the address first when this tab sent nothing", () => {
    render(<OtpPage />);
    expect(screen.getByLabelText(/email address/i)).toBeInTheDocument();
  });

  it("moves to code entry after the request, without leaving the page", async () => {
    requestTokenEmail.mockResolvedValue(undefined);
    render(<OtpPage />);

    await userEvent.type(
      screen.getByLabelText(/email address/i),
      "amara.eze@example.com",
    );
    await userEvent.click(
      screen.getByRole("button", { name: /email me a code/i }),
    );

    expect(
      await screen.findByRole("textbox", { name: "Digit 1 of 6" }),
    ).toBeInTheDocument();
  });

  it("goes straight to code entry when this tab already asked", () => {
    rememberSentEmail({ kind: "otp", email: "amara.eze@example.com" });
    render(<OtpPage />);

    expect(
      screen.getByRole("textbox", { name: "Digit 1 of 6" }),
    ).toBeInTheDocument();
  });

  it("signs in and navigates on the right code", async () => {
    rememberSentEmail({ kind: "otp", email: "amara.eze@example.com" });
    consumeOtp.mockResolvedValue({});
    render(<OtpPage />);

    await userEvent.click(
      screen.getByRole("textbox", { name: "Digit 1 of 6" }),
    );
    await userEvent.keyboard("123456");
    await userEvent.click(
      screen.getByRole("button", { name: /verify and sign in/i }),
    );

    // The dashboard, not the session history. Every one of these decided the
    // post-sign-in destination independently and all of them said /practice,
    // which is a list of what somebody had already done; the information
    // architecture has always called the dashboard home, and it now exists.
    await waitFor(() => expect(push).toHaveBeenCalledWith("/dashboard"));
  });

  it("shows the exhausted screen once the code is guessed dead", async () => {
    rememberSentEmail({ kind: "otp", email: "amara.eze@example.com" });
    consumeOtp.mockRejectedValue(
      new ApiError({
        status: 422,
        code: "CODE_ATTEMPTS_EXHAUSTED",
        message: "x",
      }),
    );
    render(<OtpPage />);

    await userEvent.click(
      screen.getByRole("textbox", { name: "Digit 1 of 6" }),
    );
    await userEvent.keyboard("123456");
    await userEvent.click(
      screen.getByRole("button", { name: /verify and sign in/i }),
    );

    expect(
      await screen.findByRole("heading", { name: /too many incorrect codes/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /send a new code/i }),
    ).toHaveAttribute("href", "/otp");
  });
});

/**
 * Which half of the screen a visit gets.
 *
 * Reported from the product: "Sign in with a one-time code takes you directly
 * to enter otp, without collecting the email that the otp would be sent to."
 * It did, and it had been doing it for the rest of the tab session, because
 * the remembered send never went stale. The screen then said "we emailed a
 * six-digit code to r…p@example.test, it is valid for 10 minutes" over six
 * empty boxes, having sent nothing, about a code that had expired long before.
 *
 * Resuming is still right while the code is alive. Asking again issues a new
 * one and kills the one already sitting in somebody's inbox, so a reload
 * mid-flow must not throw the code away.
 */
describe("OtpPage, which half a visit gets", () => {
  function remember(kind: string, email: string, at: number) {
    sessionStorage.setItem(
      "prepeet.sent-email",
      JSON.stringify({ kind, email, at }),
    );
  }

  it("asks for the address on a first visit", async () => {
    render(<OtpPage />);

    expect(await screen.findByLabelText(/email address/i)).toBeInTheDocument();
  });

  it("resumes while the code it sent could still be alive", async () => {
    remember("otp", "amara.eze@example.com", Date.now() - 60_000);
    render(<OtpPage />);

    expect(
      await screen.findByRole("textbox", { name: "Digit 1 of 6" }),
    ).toBeInTheDocument();
  });

  it("asks again once that code cannot be alive any more", async () => {
    // Eleven minutes on a ten-minute code. Showing the boxes here is offering
    // somebody a code that no longer exists, in a sentence claiming it does.
    remember("otp", "amara.eze@example.com", Date.now() - 11 * 60_000);
    render(<OtpPage />);

    expect(await screen.findByLabelText(/email address/i)).toBeInTheDocument();
    expect(
      screen.queryByRole("textbox", { name: "Digit 1 of 6" }),
    ).not.toBeInTheDocument();
  });

  it("asks again for a send it cannot date", async () => {
    // A tab open across the deploy that added the timestamp. Unknown is read
    // as stale, because resuming something undateable is the reported bug.
    sessionStorage.setItem(
      "prepeet.sent-email",
      JSON.stringify({ kind: "otp", email: "amara.eze@example.com" }),
    );
    render(<OtpPage />);

    expect(await screen.findByLabelText(/email address/i)).toBeInTheDocument();
  });

  it("does not resume from another flow's email", async () => {
    remember("password_reset", "amara.eze@example.com", Date.now());
    render(<OtpPage />);

    expect(await screen.findByLabelText(/email address/i)).toBeInTheDocument();
  });

  it("lets somebody who mistyped their address start again", async () => {
    // Without this the resend goes to the wrong address too, and the only way
    // out of a typo is to wait the code out or close the tab.
    remember("otp", "worng@example.com", Date.now());
    render(<OtpPage />);

    await userEvent.click(
      await screen.findByRole("button", { name: /different address/i }),
    );

    expect(screen.getByLabelText(/email address/i)).toBeInTheDocument();
    expect(
      screen.queryByRole("textbox", { name: "Digit 1 of 6" }),
    ).not.toBeInTheDocument();
  });

  it("forgets the address it was told to abandon", async () => {
    // Left in storage, the next visit resumes the address somebody has just
    // said is wrong.
    remember("otp", "worng@example.com", Date.now());
    render(<OtpPage />);

    await userEvent.click(
      await screen.findByRole("button", { name: /different address/i }),
    );

    expect(sessionStorage.getItem("prepeet.sent-email")).toBeNull();
  });
});
