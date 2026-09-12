import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import { TokenTrouble } from "./TokenTrouble";
import { LIFETIME_MINUTES } from "./lifetimes";

/**
 * The screen for a link that did not work.
 *
 * Its one job is to be believed. Somebody arrives here suspecting their account
 * has been changed by somebody else, and the first line has to answer that
 * before anything else.
 *
 * The window it quotes is the part that had gone wrong. The section explaining
 * why links expire claimed an hour for every flow, on a screen reached from
 * four emails whose windows are thirty, thirty, fifteen and ten minutes. A
 * number that is wrong on a screen about expiry is worse than no number: it is
 * the screen somebody reads while working out whether they were too slow.
 */

describe("TokenTrouble", () => {
  it("states the window of the flow the link came from", () => {
    render(
      <TokenTrouble
        code="TOKEN_EXPIRED"
        kind="otp"
        requestHref="/otp"
        requestLabel="Send a new code"
      />,
    );

    expect(
      screen.getByText(new RegExp(`${LIFETIME_MINUTES.otp} minutes`)),
    ).toBeInTheDocument();
  });

  it("does not quote one flow's window on another flow's screen", () => {
    // The exact defect: thirty minutes is right for verification and wrong
    // here, and both screens are this component.
    render(
      <TokenTrouble
        code="TOKEN_EXPIRED"
        kind="magic_link"
        requestHref="/magic-link"
        requestLabel="Send a new link"
      />,
    );

    expect(
      screen.queryByText(
        new RegExp(`${LIFETIME_MINUTES.verify_email} minutes`),
      ),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText(new RegExp(`${LIFETIME_MINUTES.magic_link} minutes`)),
    ).toBeInTheDocument();
  });

  it("leads with what did not happen", () => {
    // Somebody clicking a dead reset link is worried their account changed.
    render(
      <TokenTrouble
        code="TOKEN_EXPIRED"
        kind="password_reset"
        requestHref="/forgot-password"
        requestLabel="Send a new link"
      />,
    );

    expect(screen.getByText(/nothing has changed/i)).toBeInTheDocument();
  });

  it("offers a fresh email where one would help, and not where it would not", () => {
    const { rerender } = render(
      <TokenTrouble
        code="TOKEN_EXPIRED"
        kind="password_reset"
        requestHref="/forgot-password"
        requestLabel="Send a new link"
      />,
    );
    expect(
      screen.getByRole("link", { name: "Send a new link" }),
    ).toBeInTheDocument();

    // A superseded token means a newer email is already in the inbox. Offering
    // to send another would invalidate the one they should be opening.
    rerender(
      <TokenTrouble
        code="TOKEN_SUPERSEDED"
        kind="password_reset"
        requestHref="/forgot-password"
        requestLabel="Send a new link"
      />,
    );
    expect(
      screen.queryByRole("link", { name: "Send a new link" }),
    ).not.toBeInTheDocument();
  });

  it("has no accessibility violations", async () => {
    const { container } = render(
      <TokenTrouble
        code="TOKEN_USED"
        kind="verify_email"
        requestHref="/login"
        requestLabel="Back to sign in"
      />,
    );

    expect(await axe(container)).toHaveNoViolations();
  });
});

describe("TokenTrouble, the way back", () => {
  it("does not repeat the primary action as a second link", () => {
    // The shape the verification screen was in: nowhere to send somebody for a
    // fresh link, so the primary pointed at sign-in, and the standing link
    // below it said the same words to the same place.
    render(
      <TokenTrouble
        code="TOKEN_EXPIRED"
        kind="verify_email"
        requestHref="/login"
        requestLabel="Back to sign in"
      />,
    );

    expect(
      screen.getAllByRole("link", { name: /back to sign in/i }),
    ).toHaveLength(1);
  });

  it("still offers the way back when the action goes elsewhere", () => {
    render(
      <TokenTrouble
        code="TOKEN_EXPIRED"
        kind="verify_email"
        requestHref="/resend-verification"
        requestLabel="Email me a new link"
      />,
    );

    expect(
      screen.getByRole("link", { name: /back to sign in/i }),
    ).toBeInTheDocument();
  });
});
