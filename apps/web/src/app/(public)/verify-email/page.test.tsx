import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

let search = new URLSearchParams();
vi.mock("next/navigation", () => ({ useSearchParams: () => search }));

const confirmEmailVerification = vi.fn();
vi.mock("@/lib/auth/api", () => ({
  confirmEmailVerification: (...args: unknown[]) =>
    confirmEmailVerification(...args),
}));

import { ApiError } from "@/lib/api/client";

import VerifyEmailPage from "./page";

/**
 * The verification landing. The page consumes on arrival and routes success
 * to sign-in, because verifying proves the address, not the person.
 */

beforeEach(() => {
  confirmEmailVerification.mockReset();
  search = new URLSearchParams("token=vrf_x");
});

describe("VerifyEmailPage", () => {
  it("consumes the token from the link and confirms", async () => {
    confirmEmailVerification.mockResolvedValue(undefined);
    render(<VerifyEmailPage />);

    expect(
      await screen.findByText(/your email address is confirmed/i),
    ).toBeInTheDocument();
    expect(confirmEmailVerification).toHaveBeenCalledWith("vrf_x");
    // To sign-in, not a dashboard: the email could have been opened anywhere.
    expect(
      screen.getByRole("link", { name: /continue to sign in/i }),
    ).toHaveAttribute("href", "/login");
  });

  it("says what verification unlocked, as the prototype does", async () => {
    confirmEmailVerification.mockResolvedValue(undefined);
    render(<VerifyEmailPage />);

    expect(
      await screen.findByText(/screening invitations/i),
    ).toBeInTheDocument();
  });

  it("gives an already-used link its own calm outcome", async () => {
    confirmEmailVerification.mockRejectedValue(
      new ApiError({ status: 422, code: "TOKEN_USED", message: "x" }),
    );
    render(<VerifyEmailPage />);

    expect(
      await screen.findByRole("heading", { name: /already been used/i }),
    ).toBeInTheDocument();
    expect(screen.getByText(/nothing further is needed/i)).toBeInTheDocument();
  });

  /**
   * The way out of a dead link.
   *
   * This screen used to offer "Back to sign in" twice: once as its primary
   * action, because there was no resend route to point at, and once as the
   * standing link every trouble state carries. Two identical controls side by
   * side, and neither of them the thing somebody arriving here actually needs.
   */
  it("offers a fresh link as the way forward, not a second way back", async () => {
    confirmEmailVerification.mockRejectedValue(
      new ApiError({ status: 422, code: "TOKEN_EXPIRED", message: "x" }),
    );
    render(<VerifyEmailPage />);

    expect(
      await screen.findByRole("link", { name: /new link/i }),
    ).toHaveAttribute("href", "/resend-verification");
  });

  it("does not offer the same destination twice", async () => {
    confirmEmailVerification.mockRejectedValue(
      new ApiError({ status: 422, code: "TOKEN_EXPIRED", message: "x" }),
    );
    render(<VerifyEmailPage />);

    await screen.findByRole("heading", { name: /expired/i });
    // By label rather than by destination. Two links to "/" are fine when one
    // is the wordmark and one says "About Prepeet"; two saying the same words
    // are a person being asked to choose between identical options.
    const labels = screen.getAllByRole("link").map((link) => link.textContent);

    expect(new Set(labels).size, labels.join(", ")).toBe(labels.length);
  });
});
