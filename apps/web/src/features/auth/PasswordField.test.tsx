import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useForm } from "react-hook-form";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import { PasswordField } from "./PasswordField";

/**
 * The password field and its reveal.
 *
 * The prototype draws a show and hide button inside every password input, and
 * the port had it on sign-in alone: registration and the reset screen shipped
 * without it. One component rather than three call sites doing the same thing,
 * because the part that gets forgotten is not the glyph, it is saying which
 * state the toggle is in.
 *
 * The reveal is also what makes a long passphrase typeable. NIST SP 800-63B
 * asks for exactly this, on the grounds that a field nobody can see is a field
 * people put a short guessable password into.
 */

function Harness({ label = "Password" }: { label?: string }) {
  const { register } = useForm<{ secret: string }>();
  return (
    <PasswordField
      label={label}
      name="secret"
      autoComplete="new-password"
      registration={register("secret")}
    />
  );
}

describe("PasswordField", () => {
  it("starts hidden, because the person who needs a reveal is often the one being watched", () => {
    render(<Harness />);

    expect(screen.getByLabelText(/^password$/i)).toHaveAttribute(
      "type",
      "password",
    );
  });

  it("shows and hides the value, and says which it is doing", async () => {
    render(<Harness />);

    const toggle = screen.getByRole("button", { name: /show password/i });
    expect(toggle).toHaveAttribute("aria-pressed", "false");

    await userEvent.click(toggle);

    expect(screen.getByLabelText(/^password$/i)).toHaveAttribute(
      "type",
      "text",
    );
    expect(
      screen.getByRole("button", { name: /hide password/i }),
    ).toHaveAttribute("aria-pressed", "true");

    await userEvent.click(
      screen.getByRole("button", { name: /hide password/i }),
    );

    expect(screen.getByLabelText(/^password$/i)).toHaveAttribute(
      "type",
      "password",
    );
  });

  it("names the field it reveals, so two of them on one screen are told apart", () => {
    // A screen with a password and a confirmation has two of these. Both
    // announcing "Show password" leaves somebody using a screen reader to
    // guess which field they just put on display.
    render(<Harness label="Confirm password" />);

    expect(
      screen.getByRole("button", { name: /show confirm password/i }),
    ).toBeInTheDocument();
  });

  it("keeps the value out of the serialised DOM even while it is revealed", async () => {
    // Uncontrolled, so an error reporter or a session replay that reads the
    // markup finds no password in it. Revealing changes what is painted, not
    // what is serialised, and that difference is the whole reason a reveal is
    // safe to offer.
    const { container } = render(<Harness />);

    await userEvent.type(
      screen.getByLabelText(/^password$/i),
      "the-secret-password",
    );
    await userEvent.click(screen.getByRole("button", { name: /show/i }));

    expect(container.innerHTML).not.toContain("the-secret-password");
  });

  it("has no accessibility violations", async () => {
    const { container } = render(<Harness />);

    expect(await axe(container)).toHaveNoViolations();
  });
});
