import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { Checkbox } from "./Checkbox";

/**
 * The checkbox existed in three forms, and one of them was the browser's.
 *
 * Seven inputs across the prepare and profile screens rendered unstyled, which
 * in a dark theme is a light grey square in the operating system's accent
 * colour: on a page whose accent is reef teal, the only blue on the screen was
 * the control somebody had to tick.
 */
describe("a checkbox", () => {
  it("is a real checkbox, whatever it is painted like", async () => {
    const changed = vi.fn();
    render(
      <label>
        <Checkbox onChange={changed} />
        Remind me to practise
      </label>,
    );

    const box = screen.getByRole("checkbox", {
      name: /remind me to practise/i,
    });
    await userEvent.click(box);

    expect(changed).toHaveBeenCalled();
  });

  /** The label is the caller's, and clicking the words must tick the box. */
  it("is ticked by pressing its label", async () => {
    render(
      <label>
        <Checkbox defaultChecked={false} />
        Tell me when my results are ready
      </label>,
    );

    await userEvent.click(screen.getByText(/tell me when my results/i));

    expect(screen.getByRole("checkbox")).toBeChecked();
  });

  /**
   * The rule is in theme.css because Tailwind cannot carry the tick's data URI
   * in an arbitrary value. Written as utilities it emitted no CSS at all and
   * the box rendered as a solid fill with no tick, which is why this asserts
   * the class and theme.css asserts the rule behind it.
   */
  it("wears the ported class rather than platform defaults", () => {
    const { container } = render(<Checkbox />);

    expect(container.querySelector("input")?.className).toBe("checkbox");
  });

  it("can still be disabled, and says so", () => {
    render(<Checkbox disabled />);

    expect(screen.getByRole("checkbox")).toBeDisabled();
  });

  it("has no accessibility violations", async () => {
    const { container } = render(
      <label>
        <Checkbox />
        Remind me to practise
      </label>,
    );

    expect(await axe(container)).toHaveNoViolations();
  });
});
