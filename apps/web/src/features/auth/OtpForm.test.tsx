import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { ApiError } from "@/lib/api/client";

import { OtpForm } from "./OtpForm";

function renderForm(overrides: Partial<Parameters<typeof OtpForm>[0]> = {}) {
  const props = {
    email: "amara.eze@example.com",
    consume: vi.fn().mockResolvedValue(undefined),
    resend: vi.fn().mockResolvedValue(undefined),
    onSignedIn: vi.fn(),
    onTokenTrouble: vi.fn(),
    onUseAnotherAddress: vi.fn(),
    ...overrides,
  };
  render(<OtpForm {...props} />);
  return props;
}

/** Types a code into the six boxes, the way somebody does. */
async function typeCode(code: string) {
  await userEvent.click(screen.getByRole("textbox", { name: "Digit 1 of 6" }));
  await userEvent.keyboard(code);
}

const verify = () =>
  screen.getByRole("button", { name: /verify and sign in/i });

describe("OtpForm", () => {
  it("signs in with the code and the address it went to", async () => {
    const props = renderForm();

    await typeCode("123456");
    await userEvent.click(verify());

    expect(props.consume).toHaveBeenCalledWith(
      "amara.eze@example.com",
      "123456",
    );
    expect(props.onSignedIn).toHaveBeenCalled();
  });

  it("masks the address it names", () => {
    renderForm();
    expect(screen.getByText("a•••••••e@example.com")).toBeInTheDocument();
  });

  it("asks the phone for the code from the email", () => {
    renderForm();
    // one-time-code is what lets a mail app offer the digits above the
    // keyboard; without it the person transcribes by hand.
    expect(
      screen.getByRole("textbox", { name: "Digit 1 of 6" }),
    ).toHaveAttribute("autocomplete", "one-time-code");
  });

  it("refuses a non-code before the network sees it", async () => {
    // Refused by the button rather than by a message now, which is the
    // prototype's behaviour and the stronger guarantee: an incomplete code
    // cannot be submitted at all, so there is no round trip to refuse.
    const props = renderForm();

    await typeCode("12345");
    await userEvent.click(verify());

    expect(props.consume).not.toHaveBeenCalled();
  });

  it("keeps a wrong code inline with the supersession rule spelled out", async () => {
    renderForm({
      consume: vi
        .fn()
        .mockRejectedValue(
          new ApiError({ status: 422, code: "CODE_INCORRECT", message: "x" }),
        ),
    });

    await typeCode("123456");
    await userEvent.click(verify());

    expect(screen.getByText(/older codes stop working/i)).toBeInTheDocument();
  });

  it.each([
    ["CODE_ATTEMPTS_EXHAUSTED", "CODE_ATTEMPTS_EXHAUSTED"],
    ["TOKEN_EXPIRED", "TOKEN_EXPIRED"],
  ])("hands %s to the trouble screen", async (code, expected) => {
    const props = renderForm({
      consume: vi
        .fn()
        .mockRejectedValue(new ApiError({ status: 422, code, message: "x" })),
    });

    await typeCode("123456");
    await userEvent.click(verify());

    expect(props.onTokenTrouble).toHaveBeenCalledWith(expected);
  });

  it("has no accessibility violations", async () => {
    renderForm();
    // The region rule is off because this renders the form alone; on the
    // page, AuthShell's <main> is the landmark it complains about missing.
    expect(
      await axe(document.body, { rules: { region: { enabled: false } } }),
    ).toHaveNoViolations();
  });
});

/**
 * The rest of screens/otp.html, which had not been ported.
 *
 * The screen shipped as a single input, a "Sign in" button and nothing else:
 * no way to ask for another code, and no way to reach the two alternatives the
 * prototype offers. Somebody whose code never arrived had one move, which was
 * to leave.
 */
describe("OtpForm, the rest of the screen", () => {
  it("will not submit until six digits are entered", async () => {
    // The prototype disables its button until then. Submitting five digits to
    // be told they are five digits is a round trip to learn what the screen
    // already knows.
    renderForm();

    expect(verify()).toBeDisabled();

    await typeCode("318204");

    expect(verify()).toBeEnabled();
  });

  it("asks for another code, and says the old one dies", async () => {
    // The supersession rule stated before the button rather than after it.
    // Somebody with two emails open needs to know which code still works.
    const props = renderForm();

    expect(
      screen.getByText(/sending a new code cancels the previous one/i),
    ).toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: /send a new code/i }),
    );

    expect(props.resend).toHaveBeenCalledWith("amara.eze@example.com");
  });

  it("waits out the server's cooldown rather than its own guess", async () => {
    renderForm({
      resend: vi.fn().mockRejectedValue(
        new ApiError({
          status: 429,
          code: "RESEND_COOLING_DOWN",
          message: "wait",
          retryAfterSeconds: 42,
        }),
      ),
    });

    await userEvent.click(
      screen.getByRole("button", { name: /send a new code/i }),
    );

    expect(await screen.findByText(/42 seconds/i)).toBeInTheDocument();
  });

  it("does not say a code was sent when the send failed", async () => {
    renderForm({
      resend: vi
        .fn()
        .mockRejectedValue(
          new ApiError({ status: 500, code: "INTERNAL", message: "no" }),
        ),
    });

    await userEvent.click(
      screen.getByRole("button", { name: /send a new code/i }),
    );

    // The server's own message is shown, as every other refusal on these
    // screens does. What must not appear is a claim that a code was sent:
    // somebody told one is coming will wait for it, check spam, and wait again.
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.queryByText(/on its way/i)).not.toBeInTheDocument();
  });

  it("offers the two ways out the prototype offers", async () => {
    renderForm();

    expect(
      screen.getByRole("link", { name: /sign-in link instead/i }),
    ).toHaveAttribute("href", "/magic-link");
    expect(
      screen.getByRole("link", { name: /back to sign in/i }),
    ).toHaveAttribute("href", "/login");
  });

  it("clears a wrong-code message once somebody starts retyping", async () => {
    // The prototype clears on input. A refusal left on screen while the code
    // is being corrected describes a code that is no longer there.
    renderForm({
      consume: vi
        .fn()
        .mockRejectedValue(
          new ApiError({ status: 422, code: "CODE_INCORRECT", message: "x" }),
        ),
    });

    await typeCode("123456");
    await userEvent.click(verify());
    expect(screen.getByText(/older codes stop working/i)).toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("textbox", { name: "Digit 1 of 6" }),
    );
    await userEvent.keyboard("9");

    expect(
      screen.queryByText(/older codes stop working/i),
    ).not.toBeInTheDocument();
  });
});
