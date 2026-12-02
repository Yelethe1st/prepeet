import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import { AcceptScreen } from "./AcceptScreen";
import * as api from "./api";

vi.mock("./api");

const push = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push, replace: push }),
}));

/**
 * The invitation landing (SCR-05), from screens/invitation-accept.html. The
 * candidate arrives holding only a token: they see who is asking and for
 * what, accept or decline, and a link that has ended says so and names the
 * employer to contact. Consent is not asked here; it is the next screen,
 * read from the campaign's pinned disclosure once the candidate is signed in.
 */

const live: api.InvitationView = {
  status: "live",
  employer: "Northwind Health",
  role: "Registered Nurse",
  campaign_id: "00000000-0000-7000-8000-00000000c123",
  expires_at: "2026-12-09T23:59:00Z",
};

function renderScreen(token = "tok") {
  return render(<AcceptScreen token={token} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
}

afterEach(() => {
  vi.resetAllMocks();
});

describe("AcceptScreen", () => {
  it("says who is asking and for what, before anything is consumed", async () => {
    vi.mocked(api.resolveInvitation).mockResolvedValue(live);
    renderScreen();

    expect(
      await screen.findByRole("heading", {
        name: /northwind health invited you to a screening interview/i,
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("Registered Nurse")).toBeInTheDocument();
    expect(api.acceptInvitation).not.toHaveBeenCalled();
    expect(api.declineInvitation).not.toHaveBeenCalled();
    // Accepting is not consenting: the promise is that consent comes next.
    expect(
      screen.getByText(/before anything is recorded/i),
    ).toBeInTheDocument();
  });

  it("accepts and goes on to the consent screen for the campaign", async () => {
    vi.mocked(api.resolveInvitation).mockResolvedValue(live);
    vi.mocked(api.acceptInvitation).mockResolvedValue({});
    renderScreen("the-token");

    await userEvent.click(
      await screen.findByRole("button", { name: /accept and continue/i }),
    );

    await waitFor(() =>
      expect(push).toHaveBeenCalledWith(
        `/screening/consent?campaign=${live.campaign_id}`,
      ),
    );
    expect(api.acceptInvitation).toHaveBeenCalledWith("the-token");
  });

  it("asks once more before declining, then records the no without penalty", async () => {
    vi.mocked(api.resolveInvitation).mockResolvedValue(live);
    vi.mocked(api.declineInvitation).mockResolvedValue({
      ...live,
      status: "declined",
    });
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /^decline this invitation/i }),
    );
    expect(api.declineInvitation).not.toHaveBeenCalled();

    await userEvent.click(
      screen.getByRole("button", { name: /yes, decline/i }),
    );
    expect(
      await screen.findByRole("heading", { name: /you declined/i }),
    ).toBeInTheDocument();
    expect(api.declineInvitation).toHaveBeenCalledWith("tok");
  });

  it("lets a candidate step back from declining", async () => {
    vi.mocked(api.resolveInvitation).mockResolvedValue(live);
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /^decline this invitation/i }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: /keep the invitation/i }),
    );
    expect(
      screen.getByRole("button", { name: /accept and continue/i }),
    ).toBeInTheDocument();
    expect(api.declineInvitation).not.toHaveBeenCalled();
  });

  it.each([
    ["expired", /this invitation has expired/i],
    ["revoked", /this invitation was withdrawn/i],
    ["accepted", /already accepted/i],
    ["declined", /you declined/i],
    ["superseded", /a newer invitation replaced this one/i],
  ] as const)(
    "a %s link has its own outcome and names the employer",
    async (status, heading) => {
      vi.mocked(api.resolveInvitation).mockResolvedValue({
        status,
        employer: "Northwind Health",
      });
      renderScreen();

      expect(
        await screen.findByRole("heading", { name: heading }),
      ).toBeInTheDocument();
      expect(screen.getByText(/northwind health/i)).toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: /accept/i }),
      ).not.toBeInTheDocument();
    },
  );

  it("refuses a token that names nothing without saying more", async () => {
    vi.mocked(api.resolveInvitation).mockRejectedValue(
      new ApiError({ status: 404, code: "NOT_FOUND", message: "x" }),
    );
    renderScreen();

    expect(
      await screen.findByRole("heading", { name: /link is not valid/i }),
    ).toBeInTheDocument();
  });

  it("treats a missing token as an invalid link without calling anything", () => {
    renderScreen("");
    expect(
      screen.getByRole("heading", { name: /link is not valid/i }),
    ).toBeInTheDocument();
    expect(api.resolveInvitation).not.toHaveBeenCalled();
  });

  it("shows the link's ending when it ended between reading and accepting", async () => {
    vi.mocked(api.resolveInvitation)
      .mockResolvedValueOnce(live)
      .mockResolvedValue({ status: "revoked", employer: "Northwind Health" });
    vi.mocked(api.acceptInvitation).mockRejectedValue(
      new ApiError({ status: 409, code: "INVITATION_NOT_LIVE", message: "x" }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /accept and continue/i }),
    );
    expect(
      await screen.findByRole("heading", { name: /withdrawn/i }),
    ).toBeInTheDocument();
    expect(push).not.toHaveBeenCalled();
  });

  it("names a failure to load with a reference and a retry", async () => {
    vi.mocked(api.resolveInvitation).mockRejectedValue(
      new ApiError({
        status: 500,
        message: "x",
        requestId: "req-42",
      }),
    );
    renderScreen();

    expect(await screen.findByText(/req-42/)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /try again/i }),
    ).toBeInTheDocument();
  });

  it("says plainly when accepting fails for another reason", async () => {
    vi.mocked(api.resolveInvitation).mockResolvedValue(live);
    vi.mocked(api.acceptInvitation).mockRejectedValue(
      new ApiError({ status: 503, message: "Try again shortly." }),
    );
    renderScreen();

    await userEvent.click(
      await screen.findByRole("button", { name: /accept and continue/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /try again shortly/i,
    );
  });
});
