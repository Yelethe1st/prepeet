import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const push = vi.fn();
vi.mock("next/navigation", () => ({ useRouter: () => ({ push }) }));

const requestTokenEmail = vi.fn();
vi.mock("@/lib/auth/api", () => ({
  requestTokenEmail: (...args: unknown[]) => requestTokenEmail(...args),
}));

import { readSentEmail } from "@/features/auth/sentEmail";

import ResendVerificationPage from "./page";

/**
 * Asking for a fresh verification link.
 *
 * The route that was missing, and its absence was not cosmetic. DEC-25 lets an
 * unverified address sign in and practise, and refuses the things that reach
 * somebody else. Without this page there was no way back from that refusal, and
 * no way back from a link that had expired: the expired screen pointed its only
 * action at sign-in, which is where the person had just come from.
 *
 * Public rather than behind a session, because the two people who need it are a
 * person who clicked a dead link in their inbox and may not be signed in, and a
 * person who was just refused and is. A public form costs nothing here: the
 * server answers 202 whatever the address, so this page cannot be used to find
 * out who holds an account.
 */

beforeEach(() => {
  push.mockReset();
  requestTokenEmail.mockReset();
  sessionStorage.clear();
});

describe("ResendVerificationPage", () => {
  it("requests a verification email, remembers it, and moves to check-email", async () => {
    requestTokenEmail.mockResolvedValue(undefined);
    render(<ResendVerificationPage />);

    await userEvent.type(
      screen.getByLabelText(/email address/i),
      "amara.eze@example.com",
    );
    await userEvent.click(screen.getByRole("button", { name: /new link/i }));

    await waitFor(() => expect(push).toHaveBeenCalledWith("/check-email"));
    expect(requestTokenEmail).toHaveBeenCalledWith(
      "verify_email",
      "amara.eze@example.com",
    );
    expect(readSentEmail()).toMatchObject({
      kind: "verify_email",
      email: "amara.eze@example.com",
    });
  });

  it("asks for the verification email and not one of the other three", async () => {
    // One form serves four flows and the kind is the only thing separating
    // them. A page wired to the wrong one would send a working email for the
    // wrong purpose, which is the kind of mistake that reads as correct.
    requestTokenEmail.mockResolvedValue(undefined);
    render(<ResendVerificationPage />);

    await userEvent.type(
      screen.getByLabelText(/email address/i),
      "amara.eze@example.com",
    );
    await userEvent.click(screen.getByRole("button", { name: /new link/i }));

    await waitFor(() => expect(requestTokenEmail).toHaveBeenCalledOnce());
    expect(requestTokenEmail.mock.calls[0]?.[0]).toBe("verify_email");
  });
});
