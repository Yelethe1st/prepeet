import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import { AuthColumn } from "./AuthColumn";

/**
 * The single-column authentication layout.
 *
 * The prototype has two, and the port had one. `login.html` and `register.html`
 * are the two-panel `.auth`, where a candidate's words argue for the product;
 * every other authentication screen is `.auth-full`, a centred card belonging
 * to somebody who has already decided and is partway through something. Using
 * the two-panel layout everywhere put a testimonial about failing nineteen
 * interviews beside a box for typing six digits.
 */

describe("AuthColumn", () => {
  it("puts its content in the main landmark", () => {
    render(
      <AuthColumn>
        <button type="button">Verify and sign in</button>
      </AuthColumn>,
    );

    expect(screen.getByRole("main")).toContainElement(
      screen.getByRole("button", { name: "Verify and sign in" }),
    );
  });

  it("does not draw the story panel", () => {
    // The whole point of the second layout. If this ever renders it, the two
    // layouts have collapsed back into one.
    render(
      <AuthColumn>
        <p>Content</p>
      </AuthColumn>,
    );

    expect(
      screen.queryByRole("complementary", { name: /story/i }),
    ).not.toBeInTheDocument();
  });

  it("offers the theme toggle the prototype puts on every auth screen", () => {
    render(
      <AuthColumn>
        <p>Content</p>
      </AuthColumn>,
    );

    expect(
      screen.getByRole("button", { name: /theme|dark|light/i }),
    ).toBeInTheDocument();
  });

  it("carries the brand, and a footer that leads back to sign-in", () => {
    render(
      <AuthColumn>
        <p>Content</p>
      </AuthColumn>,
    );

    expect(screen.getByLabelText("Prepeet home")).toBeInTheDocument();
    expect(
      within(screen.getByRole("contentinfo")).getByRole("link", {
        name: "Sign in",
      }),
    ).toHaveAttribute("href", "/login");
  });

  it("offers a skip link before anything else", () => {
    render(
      <AuthColumn>
        <p>Content</p>
      </AuthColumn>,
    );

    expect(
      screen.getByRole("link", { name: /skip to main content/i }),
    ).toHaveAttribute("href", "#main-content");
  });

  it("has no accessibility violations", async () => {
    const { container } = render(
      <AuthColumn>
        <h1>Enter your one-time code</h1>
      </AuthColumn>,
    );

    expect(await axe(container)).toHaveNoViolations();
  });
});
