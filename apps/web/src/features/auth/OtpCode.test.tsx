import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import { OtpCode } from "./OtpCode";

/**
 * The six boxes, from screens/otp.html.
 *
 * The port had shipped one input instead, on the argument that six inputs for
 * one value fight paste, autofill and focus order. That argument is only true
 * of a naive implementation, and the prototype had already answered it: it
 * says "paste the whole code into any box", and names the arrow keys and
 * backspace in its own hint. So the boxes are the design and the behaviours
 * are the requirement, which is what these tests are.
 *
 * The one that matters most is paste. A six-digit code arrives in an email and
 * is copied whole; a control that accepted only the first character of it
 * would be the single worst thing this screen could do.
 */

function Harness({
  onChange = vi.fn(),
}: {
  onChange?: (next: string) => void;
}) {
  const [value, setValue] = useState("");
  return (
    <OtpCode
      value={value}
      onChange={(next) => {
        setValue(next);
        onChange(next);
      }}
    />
  );
}

function boxes() {
  return screen.getAllByRole("textbox");
}

describe("OtpCode", () => {
  it("renders six boxes, each saying which digit it is", () => {
    render(<Harness />);

    expect(boxes()).toHaveLength(6);
    expect(
      screen.getByRole("textbox", { name: "Digit 1 of 6" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("textbox", { name: "Digit 6 of 6" }),
    ).toBeInTheDocument();
  });

  it("moves to the next box as digits are typed", async () => {
    render(<Harness />);

    await userEvent.click(boxes()[0]!);
    await userEvent.keyboard("31");

    expect(boxes()[0]).toHaveValue("3");
    expect(boxes()[1]).toHaveValue("1");
    expect(boxes()[2]).toHaveFocus();
  });

  it("takes a whole code pasted into any box", async () => {
    // The behaviour the prototype names in its own hint, and the one somebody
    // actually does: the code is copied out of an email in one piece.
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    await userEvent.click(boxes()[3]!);
    await userEvent.paste("318204");

    expect(onChange).toHaveBeenLastCalledWith("318204");
    expect(boxes()[5]).toHaveValue("4");
  });

  it("ignores anything that is not a digit", async () => {
    // A code copied from an email often brings a space or a newline with it.
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    await userEvent.click(boxes()[0]!);
    await userEvent.paste(" 318 204\n");

    expect(onChange).toHaveBeenLastCalledWith("318204");
  });

  it("does not let a typed letter into a box", async () => {
    render(<Harness />);

    await userEvent.click(boxes()[0]!);
    await userEvent.keyboard("a");

    expect(boxes()[0]).toHaveValue("");
  });

  it("moves between boxes with the arrow keys", async () => {
    render(<Harness />);

    await userEvent.click(boxes()[2]!);
    await userEvent.keyboard("{ArrowLeft}");
    expect(boxes()[1]).toHaveFocus();

    await userEvent.keyboard("{ArrowRight}{ArrowRight}");
    expect(boxes()[3]).toHaveFocus();
  });

  it("backspaces into the previous box when this one is empty", async () => {
    // Otherwise correcting a typo means clicking, and the prototype's hint
    // promises backspace does it.
    render(<Harness />);

    await userEvent.click(boxes()[0]!);
    await userEvent.keyboard("31");
    await userEvent.keyboard("{Backspace}");

    expect(boxes()[1]).toHaveValue("");
    expect(boxes()[1]).toHaveFocus();

    await userEvent.keyboard("{Backspace}");
    expect(boxes()[0]).toHaveValue("");
    expect(boxes()[0]).toHaveFocus();
  });

  it("counts the digits entered, out loud", async () => {
    // A live region, because somebody using a screen reader cannot see six
    // boxes filling up and the count is how they know where they are.
    render(<Harness />);

    expect(screen.getByRole("status")).toHaveTextContent(
      "0 of 6 digits entered",
    );

    await userEvent.click(boxes()[0]!);
    await userEvent.keyboard("318");

    expect(screen.getByRole("status")).toHaveTextContent(
      "3 of 6 digits entered",
    );
  });

  it("offers the code the phone has, on the first box only", () => {
    // one-time-code on every box makes a phone offer the same code six times.
    render(<Harness />);

    expect(boxes()[0]).toHaveAttribute("autocomplete", "one-time-code");
    expect(boxes()[1]).not.toHaveAttribute("autocomplete", "one-time-code");
  });

  it("asks phones for a numeric keypad", () => {
    for (const box of (render(<Harness />), boxes())) {
      expect(box).toHaveAttribute("inputmode", "numeric");
    }
  });

  it("has no accessibility violations", async () => {
    const { container } = render(<Harness />);

    expect(await axe(container)).toHaveNoViolations();
  });

  it("takes a whole code a phone fills into one box", async () => {
    // What `one-time-code` autofill does: the platform puts the entire code
    // into the field it decided to fill. Treated as a paste, because it is
    // one, and a control that kept only the last digit of it would look like
    // autofill was broken.
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    fireEvent.change(boxes()[0]!, { target: { value: "318204" } });

    expect(onChange).toHaveBeenLastCalledWith("318204");
  });

  it("lets a digit be typed over", async () => {
    // Each box holds one character and is full once a digit is in it. Without
    // selecting on focus the keystroke is simply refused, which reads as a
    // box that has stopped responding.
    render(<Harness />);

    await userEvent.click(boxes()[0]!);
    await userEvent.keyboard("3");
    await userEvent.click(boxes()[0]!);
    await userEvent.keyboard("9");

    expect(boxes()[0]).toHaveValue("9");
  });

  it("goes to the ends with Home and End", async () => {
    render(<Harness />);

    await userEvent.click(boxes()[2]!);
    await userEvent.keyboard("{End}");
    expect(boxes()[5]).toHaveFocus();

    await userEvent.keyboard("{Home}");
    expect(boxes()[0]).toHaveFocus();
  });
});
