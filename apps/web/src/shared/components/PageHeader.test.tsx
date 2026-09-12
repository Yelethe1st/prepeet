import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import { PageHeader } from "./PageHeader";

/**
 * The header every signed-in screen opens with.
 *
 * It exists because its absence was the single most visible defect in the
 * product: nineteen pages carried `className="page-header"`, a prototype class
 * name that survived the Tailwind conversion with nothing defining it, so every
 * page title in the application rendered at body size in body weight. A title
 * that is not a title is why a finished screen reads as an unfinished one.
 */
describe("a page header", () => {
  it("puts the page's name in the one heading a screen reader looks for", () => {
    render(<PageHeader title="Skills" />);

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      "Skills",
    );
  });

  it("carries a description and the actions for the page", () => {
    render(
      <PageHeader
        title="Practice"
        description="Your practice sessions live here."
        actions={<button type="button">Start an interview</button>}
      />,
    );

    expect(
      screen.getByText("Your practice sessions live here."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Start an interview" }),
    ).toBeInTheDocument();
  });

  /**
   * The eyebrow is where the page says which part of the product it belongs
   * to, as `candidate-sessions.html` says "YOUR PRACTICE" above "Sessions".
   */
  it("shows an eyebrow above the title when one is given", () => {
    render(<PageHeader eyebrow="Your practice" title="Sessions" />);

    expect(screen.getByText("Your practice")).toBeInTheDocument();
  });

  /**
   * A heading and nothing else is the common case, and the elements that are
   * not there must not leave their spacing behind.
   */
  it("renders nothing for the parts it was not given", () => {
    const { container } = render(<PageHeader title="Goals" />);

    expect(container.querySelectorAll("p")).toHaveLength(0);
  });

  it("has no accessibility violations", async () => {
    const { container } = render(
      <PageHeader
        eyebrow="Your practice"
        title="Sessions"
        description="Everything you have recorded, newest first."
        actions={<button type="button">Start an interview</button>}
      />,
    );

    expect(await axe(container)).toHaveNoViolations();
  });
});
