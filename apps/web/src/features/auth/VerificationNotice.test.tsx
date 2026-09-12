import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { ApiError } from "@/lib/api/client";

import { VerificationNotice } from "./VerificationNotice";

/**
 * Telling somebody their address is not confirmed, before something refuses
 * them for it.
 *
 * DEC-25 lets an unverified address sign in, read and practise, and refuses
 * everything whose cost falls on another person. That is the right policy and
 * it had no surface: the flag was invisible after sign-in, so the first time
 * anybody learned about it was a refusal on an action they had already decided
 * to take, with nothing on that screen offering a way to fix it.
 *
 * The notice is deliberately not alarming. Nothing is broken, nothing is
 * suspended, and the person may well be here to practise, which works. What it
 * must not do is imply the account is at risk, because that is the shape of
 * every phishing email about an unconfirmed address.
 */

const resend = vi.fn();

beforeEach(() => {
  resend.mockReset();
});

function renderNotice() {
  return render(
    <VerificationNotice email="amara.eze@example.com" resend={resend} />,
  );
}

describe("VerificationNotice", () => {
  it("says what still works, not only what does not", async () => {
    renderNotice();

    expect(screen.getByText(/practise/i)).toBeInTheDocument();
  });

  it("sends to the address already signed in, without asking for it again", async () => {
    resend.mockResolvedValue(undefined);
    renderNotice();

    await userEvent.click(screen.getByRole("button", { name: /send/i }));

    expect(resend).toHaveBeenCalledWith("amara.eze@example.com");
  });

  it("confirms the send where a screen reader will hear it", async () => {
    resend.mockResolvedValue(undefined);
    renderNotice();

    await userEvent.click(screen.getByRole("button", { name: /send/i }));

    expect(await screen.findByRole("status")).toHaveTextContent(/sent/i);
  });

  it("shows the server's wait rather than a guess when it is cooling down", async () => {
    // The cooldown belongs to the server. A local estimate that disagrees is a
    // button that looks ready and is refused, which reads as a broken button.
    resend.mockRejectedValue(
      new ApiError({
        status: 429,
        code: "RESEND_COOLING_DOWN",
        message: "wait",
        retryAfterSeconds: 45,
      }),
    );
    renderNotice();

    await userEvent.click(screen.getByRole("button", { name: /send/i }));

    expect(await screen.findByText(/45/)).toBeInTheDocument();
  });

  it("does not claim an email was sent when the send failed", async () => {
    // The failure that matters most. Somebody told the link is on its way will
    // wait for it, check spam, and wait again.
    resend.mockRejectedValue(
      new ApiError({ status: 500, code: "INTERNAL", message: "no" }),
    );
    renderNotice();

    await userEvent.click(screen.getByRole("button", { name: /send/i }));

    await waitFor(() => expect(resend).toHaveBeenCalledOnce());
    expect(screen.queryByText(/on its way|sent/i)).not.toBeInTheDocument();
  });

  it("does not send twice while the first send is in flight", async () => {
    let release: () => void = () => {};
    resend.mockReturnValue(
      new Promise<void>((resolve) => {
        release = resolve;
      }),
    );
    renderNotice();

    const button = screen.getByRole("button", { name: /send/i });
    await userEvent.click(button);
    await userEvent.click(button);

    expect(resend).toHaveBeenCalledOnce();
    release();
  });

  it("has no accessibility violations", async () => {
    const { container } = renderNotice();

    expect(await axe(container)).toHaveNoViolations();
  });
});
