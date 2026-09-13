import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Band } from "./Band";

/**
 * The band scale, and the one promise it has to keep.
 *
 * tokens.css states it in a comment over the `--score-*` block: never the only
 * signal, every band drawn with its name beside it. Nothing enforced that until
 * this component existed, and a band rendered as a colour alone is unreadable
 * in greyscale, at increased contrast, and when read aloud.
 */
describe("a band", () => {
  it("always says its own word", () => {
    render(<Band band="Developing" />);

    expect(screen.getByText("Developing")).toBeInTheDocument();
  });

  it("takes its colour from the score scale rather than a literal", () => {
    const { container } = render(<Band band="Strong" />);

    expect(container.innerHTML).toMatch(/score-strong/);
    expect(container.innerHTML).not.toMatch(/#[0-9a-f]{3,6}/i);
  });

  /** The bands are the rubric's words, and rubrics differ in their casing. */
  it("recognises a band whatever case the rubric wrote it in", () => {
    const { container } = render(<Band band="solid" />);

    expect(container.innerHTML).toMatch(/score-solid/);
  });

  /**
   * A rubric version may introduce a word this build has never seen. Rendering
   * nothing, or guessing a colour, would be worse than the neutral swatch and
   * the word itself.
   */
  it("still renders a band from a scale it does not know", () => {
    const { container } = render(<Band band="Exceptional" />);

    expect(screen.getByText("Exceptional")).toBeInTheDocument();
    expect(container.innerHTML).toMatch(/score-insufficient/);
  });

  /** The word carries the meaning, so the swatch must not be read out too. */
  it("hides the swatch from assistive technology", () => {
    const { container } = render(<Band band="Solid" />);

    expect(container.querySelector('[aria-hidden="true"]')).toBeInTheDocument();
  });
});
