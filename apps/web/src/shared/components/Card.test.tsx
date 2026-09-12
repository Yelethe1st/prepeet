import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import { Card, CardBody, CardFooter, CardHeader } from "./Card";

/**
 * The prototype's most-used primitive, and the one the port never built.
 *
 * Almost every block on a candidate screen is a `.card`: the readiness dial,
 * the competency snapshot, each recommendation, the status legend, every aside.
 * Screens were written with `className="card"` on a div, which Tailwind emits
 * nothing for, so the blocks that give those screens their structure had no
 * surface, no border and no separation from the page behind them.
 */
describe("a card", () => {
  it("renders what it is given", () => {
    render(
      <Card>
        <CardBody>Readiness for Senior Backend Engineer</CardBody>
      </Card>,
    );

    expect(
      screen.getByText("Readiness for Senior Backend Engineer"),
    ).toBeInTheDocument();
  });

  /**
   * The header, body and footer are the prototype's three regions, and the
   * rules between them are what make a card read as one thing with parts
   * rather than as text in a box.
   */
  it("separates a header and a footer from the body", () => {
    const { container } = render(
      <Card>
        <CardHeader>
          <h2>This week</h2>
        </CardHeader>
        <CardBody>Two of three sessions.</CardBody>
        <CardFooter>Manage goals</CardFooter>
      </Card>,
    );

    expect(screen.getByRole("heading", { name: "This week" })).toBeVisible();

    const card = container.firstElementChild;
    const [header, body, footer] = [...(card?.children ?? [])];
    expect(header?.className).toMatch(/border-b/);
    expect(body?.textContent).toBe("Two of three sessions.");
    expect(footer?.className).toMatch(/border-t/);
  });

  /** `.card-subtle` and `.card-accent`, which the asides and the callouts use. */
  it("carries the prototype's tones", () => {
    const { container } = render(
      <>
        <Card tone="subtle">quiet</Card>
        <Card tone="accent">important</Card>
      </>,
    );

    const [subtle, accent] = [...container.children];
    expect(subtle?.className).toMatch(/bg-surface-2/);
    expect(accent?.className).toMatch(/border-l-/);
  });

  /**
   * A card that is a link is one element, not a div with a link inside it.
   * The recommendation cards on the dashboard are whole-card targets, and a
   * card whose clickable part is only its title is a target people miss.
   */
  it("can be the link itself", () => {
    render(
      <Card href="/practice/new">
        <CardBody>Ownership and follow-through</CardBody>
      </Card>,
    );

    expect(
      screen.getByRole("link", { name: /ownership and follow-through/i }),
    ).toHaveAttribute("href", "/practice/new");
  });

  /** A card is a container, so it must not invent a landmark or a heading. */
  it("adds no roles of its own", async () => {
    const { container } = render(
      <Card>
        <CardHeader>
          <h2>Last coaching note</h2>
        </CardHeader>
        <CardBody>
          You reach for the fix before you describe the diagnosis.
        </CardBody>
      </Card>,
    );

    expect(await axe(container)).toHaveNoViolations();
  });
});
