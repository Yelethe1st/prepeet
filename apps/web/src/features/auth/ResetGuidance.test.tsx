import { render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import * as api from "@/lib/auth/api";
import { QueryProvider } from "@/lib/api/QueryProvider";

import { LIFETIME_MINUTES } from "./lifetimes";
import { ResetGuidance } from "./ResetGuidance";

vi.mock("@/lib/auth/api");

/**
 * Everything screens/forgot-password.html puts below the form, which the port
 * had left off entirely.
 *
 * The screen was a heading, a field and a button. The prototype's is mostly
 * explanation, and the explanation is the point: this is the screen somebody
 * reaches when they are already locked out and slightly worried, and every
 * section on it answers a question they are about to ask. What the email looks
 * like, so they can find it. How long they have. Why nothing arrived. What to
 * do if they never had a password in the first place.
 */

function renderGuidance() {
  return render(<ResetGuidance />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.mocked(api.listOAuthProviders).mockReset();
  // The provider list is remembered across visits now, and jsdom keeps one
  // storage for the whole file: without this, the first test to answer decides
  // what every later test paints before its own mock is consulted.
  localStorage.clear();
});

describe("ResetGuidance", () => {
  it("names the subject line of the email it is about to send", async () => {
    // So somebody can find it in a crowded inbox, and know it is the right
    // one. The subject is the sender's, taken from the template rather than
    // invented here.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });
    renderGuidance();

    expect(screen.getByText(/reset your password/i)).toBeInTheDocument();
  });

  it("states the window the server actually gives", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });
    renderGuidance();

    expect(
      screen.getByText(
        new RegExp(`${LIFETIME_MINUTES.password_reset} minutes`),
      ),
    ).toBeInTheDocument();
  });

  it("warns that a reset signs out every other device", async () => {
    // True, and worth saying before the button rather than after: the reset
    // revokes every session in the same transaction, including an interview
    // somebody left running elsewhere.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });
    renderGuidance();

    expect(
      screen.getByText(/signs out every other device/i),
    ).toBeInTheDocument();
  });

  it("explains why nothing may arrive, without saying whether the account exists", async () => {
    // The screen's one security-relevant sentence. The server answers
    // identically for a known and an unknown address, and somebody staring at
    // an empty inbox deserves to know that is deliberate rather than broken.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });
    renderGuidance();

    expect(
      screen.getByText(/same confirmation whether or not an account exists/i),
    ).toBeInTheDocument();
  });

  it("offers the single sign-on way out when this deployment has providers", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });
    renderGuidance();

    expect(
      await screen.findByRole("link", { name: /single sign-on/i }),
    ).toHaveAttribute("href", "/login");
  });

  it("says nothing about single sign-on when there is none to use", async () => {
    // The prototype names Google, Microsoft and Okta outright. A deployment
    // with no provider configured would be telling somebody to go back and
    // press a button that is not on the screen.
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });
    renderGuidance();

    await waitFor(() =>
      expect(vi.mocked(api.listOAuthProviders)).toHaveBeenCalled(),
    );
    expect(
      screen.queryByText(/no Prepeet password to reset/i),
    ).not.toBeInTheDocument();
  });

  it("offers the other ways in", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({ providers: [] });
    renderGuidance();

    expect(
      screen.getByRole("link", { name: /one-time sign-in link/i }),
    ).toHaveAttribute("href", "/magic-link");
    expect(
      screen.getByRole("link", { name: /six-digit code/i }),
    ).toHaveAttribute("href", "/otp");
    expect(
      screen.getByRole("link", { name: /do not have an account/i }),
    ).toHaveAttribute("href", "/register");
  });

  it("has no accessibility violations", async () => {
    vi.mocked(api.listOAuthProviders).mockResolvedValue({
      providers: [{ id: "google", label: "Google" }],
    });
    const { container } = renderGuidance();

    await screen.findByRole("link", { name: /single sign-on/i });
    expect(await axe(container)).toHaveNoViolations();
  });
});
