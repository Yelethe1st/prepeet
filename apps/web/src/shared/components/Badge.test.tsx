import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { axe } from "vitest-axe";

import { Badge } from "./Badge";

/**
 * The small status pill the prototype puts on every row that has a state.
 *
 * The tone is a prop rather than a class, so the six meanings stay six and a
 * seventh cannot be invented at a call site. Nothing here is carried by colour
 * alone: the pill always contains its own word, which is the rule that keeps a
 * "Reviewed" row distinguishable from a "Processing" one in greyscale.
 */
describe("a badge", () => {
  it("says its own word rather than relying on its colour", () => {
    render(<Badge tone="success">Reviewed</Badge>);

    expect(screen.getByText("Reviewed")).toBeInTheDocument();
  });

  it("paints each tone from the palette rather than a hard-coded value", () => {
    const { container } = render(
      <>
        <Badge tone="neutral">Ended early</Badge>
        <Badge tone="primary">Practice</Badge>
        <Badge tone="warning">Developing</Badge>
        <Badge tone="danger">Failed</Badge>
        <Badge tone="info">Processing</Badge>
        <Badge tone="outline">ses_7Kq2XA</Badge>
      </>,
    );

    for (const badge of container.children) {
      expect(badge.className).not.toMatch(/#[0-9a-f]{3,6}/i);
      expect(badge.className).toMatch(/text-/);
    }
  });

  it("is never wider than where it sits, so a long label wraps", () => {
    render(
      <Badge tone="primary">
        Debugging, incident response and operational ownership
      </Badge>,
    );

    const badge = screen.getByText(/debugging/i);
    expect(badge).toHaveClass("max-w-full");
    expect(badge).not.toHaveClass("whitespace-nowrap");
  });

  it("has no accessibility violations", async () => {
    const { container } = render(<Badge tone="success">Reviewed</Badge>);

    expect(await axe(container)).toHaveNoViolations();
  });
});
