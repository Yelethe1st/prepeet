import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const push = vi.fn();
vi.mock("next/navigation", () => ({ useRouter: () => ({ push }) }));

const requestTokenEmail = vi.fn();
const listOAuthProviders = vi.fn();
vi.mock("@/lib/auth/api", () => ({
  requestTokenEmail: (...args: unknown[]) => requestTokenEmail(...args),
  // The guidance below the form asks which providers exist, so that it can
  // stay quiet about single sign-on on a deployment that has none.
  listOAuthProviders: () => listOAuthProviders(),
}));

import { QueryProvider } from "@/lib/api/QueryProvider";
import { readSentEmail } from "@/features/auth/sentEmail";

import ForgotPasswordPage from "./page";

/**
 * The recovery request route. What only the page does: wires the reset flow
 * into the shared form, remembers what was sent for the next screen, and goes
 * there.
 */

beforeEach(() => {
  push.mockReset();
  requestTokenEmail.mockReset();
  listOAuthProviders.mockReset();
  listOAuthProviders.mockResolvedValue({ providers: [] });
  sessionStorage.clear();
});

describe("ForgotPasswordPage", () => {
  it("requests a reset email, remembers it, and moves to check-email", async () => {
    requestTokenEmail.mockResolvedValue(undefined);
    render(<ForgotPasswordPage />, { wrapper: QueryProvider });

    await userEvent.type(
      screen.getByLabelText(/email address/i),
      "amara.eze@example.com",
    );
    await userEvent.click(screen.getByRole("button", { name: /reset link/i }));

    await waitFor(() => expect(push).toHaveBeenCalledWith("/check-email"));
    expect(requestTokenEmail).toHaveBeenCalledWith(
      "password_reset",
      "amara.eze@example.com",
    );
    // The next screen reads this; the URL deliberately carries nothing.
    expect(readSentEmail()).toMatchObject({
      kind: "password_reset",
      email: "amara.eze@example.com",
    });
  });
  it("explains what the email will be, before it is sent", async () => {
    // The screen was a heading, a field and a button. The prototype's is
    // mostly explanation, and somebody arriving here is already locked out.
    render(<ForgotPasswordPage />, { wrapper: QueryProvider });

    expect(
      screen.getByText(/what happens after you press that button/i),
    ).toBeInTheDocument();
  });

  it("offers the way back where the prototype puts it", async () => {
    render(<ForgotPasswordPage />, { wrapper: QueryProvider });

    expect(
      screen.getByRole("link", { name: /back to sign in/i }),
    ).toHaveAttribute("href", "/login");
  });
});
