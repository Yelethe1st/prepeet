import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { QueryProvider } from "@/lib/api/QueryProvider";
import { ApiError } from "@/lib/api/client";

import * as api from "@/lib/auth/api";
import { StepUp } from "./StepUp";

vi.mock("@/lib/auth/api");

/**
 * The recovery for STEP_UP_REQUIRED. Proving who you are again happens where
 * the person is, without signing out, and works for everybody: by a code
 * emailed to their own address, which every account has, or by password, which
 * some do. Once proved, the action the person was taking goes ahead.
 */

function renderStepUp() {
  const confirmed = vi.fn();
  const cancelled = vi.fn();
  render(<StepUp onConfirmed={confirmed} onCancel={cancelled} />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryProvider>{children}</QueryProvider>
    ),
  });
  return { confirmed, cancelled };
}

afterEach(() => {
  vi.resetAllMocks();
});

describe("StepUp", () => {
  it("confirms by an emailed code, and then lets the action go ahead", async () => {
    vi.mocked(api.requestReauthenticationCode).mockResolvedValue();
    vi.mocked(api.reauthenticate).mockResolvedValue({} as never);
    const { confirmed } = renderStepUp();

    expect(
      screen.getByRole("group", { name: /confirm it's you/i }),
    ).toHaveTextContent(/recent sign-in/i);
    await userEvent.click(
      screen.getByRole("button", { name: /email me a code/i }),
    );
    expect(api.requestReauthenticationCode).toHaveBeenCalled();

    await userEvent.type(
      await screen.findByRole("textbox", { name: /6-digit code/i }),
      "123456",
    );
    await userEvent.click(screen.getByRole("button", { name: /^confirm$/i }));

    await waitFor(() => expect(confirmed).toHaveBeenCalledTimes(1));
    expect(api.reauthenticate).toHaveBeenCalledWith({ code: "123456" });
  });

  it("confirms by password for a person who has one", async () => {
    vi.mocked(api.reauthenticate).mockResolvedValue({} as never);
    const { confirmed } = renderStepUp();

    await userEvent.click(
      screen.getByRole("button", { name: /use my password instead/i }),
    );
    await userEvent.type(screen.getByLabelText(/password/i), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: /^confirm$/i }));

    await waitFor(() => expect(confirmed).toHaveBeenCalledTimes(1));
    expect(api.reauthenticate).toHaveBeenCalledWith({
      password: "correct horse",
    });
    expect(api.requestReauthenticationCode).not.toHaveBeenCalled();
  });

  it("says a wrong proof is wrong and lets the person try again", async () => {
    vi.mocked(api.requestReauthenticationCode).mockResolvedValue();
    vi.mocked(api.reauthenticate).mockRejectedValue(
      new ApiError({
        status: 422,
        code: "CODE_INCORRECT",
        message: "That code is not right.",
      }),
    );
    const { confirmed } = renderStepUp();

    await userEvent.click(
      screen.getByRole("button", { name: /email me a code/i }),
    );
    await userEvent.type(
      await screen.findByRole("textbox", { name: /6-digit code/i }),
      "000000",
    );
    await userEvent.click(screen.getByRole("button", { name: /^confirm$/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/not right/i);
    expect(confirmed).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: /^confirm$/i })).toBeEnabled();
  });

  it("will not send a code that is not six digits", async () => {
    vi.mocked(api.requestReauthenticationCode).mockResolvedValue();
    renderStepUp();
    await userEvent.click(
      screen.getByRole("button", { name: /email me a code/i }),
    );
    await userEvent.type(
      await screen.findByRole("textbox", { name: /6-digit code/i }),
      "12",
    );
    await userEvent.click(screen.getByRole("button", { name: /^confirm$/i }));
    expect(api.reauthenticate).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(/six digits/i);
  });

  it("says why a code could not be sent, in the server's words", async () => {
    vi.mocked(api.requestReauthenticationCode).mockRejectedValue(
      new ApiError({
        status: 429,
        code: "RATE_LIMITED",
        message: "Wait a minute before asking for another code.",
      }),
    );
    renderStepUp();
    await userEvent.click(
      screen.getByRole("button", { name: /email me a code/i }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /wait a minute/i,
    );
  });

  it("can be stepped back from", async () => {
    const { cancelled, confirmed } = renderStepUp();
    await userEvent.click(screen.getByRole("button", { name: /cancel/i }));
    expect(cancelled).toHaveBeenCalledTimes(1);
    expect(confirmed).not.toHaveBeenCalled();
  });
});
