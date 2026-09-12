import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

/**
 * The control sizes, checked against the stylesheet they were ported from.
 *
 * Every value in Button and Input came from `.btn` and `.input` in
 * screens/assets/css/components.css, and three of them had quietly stopped
 * agreeing: the input had grown from the small type step to the base one and
 * lost the stronger border, and the large button had kept the default radius,
 * so a 48px call to action was a tall version of the ordinary button rather
 * than the rounder thing the prototype draws.
 *
 * Nothing catches that. A type size is not a type error, the visual baselines
 * were regenerated after the drift and accepted it, and the class names are
 * all real so the Tailwind guard passes.
 *
 * So this reads the prototype and fails in both directions. A component that
 * stops matching fails, and so does a prototype rule that changes without the
 * component following, which is the half a port usually misses.
 */

function prototypeCss(): string {
  return readFileSync(
    resolve(process.cwd(), "../../screens/assets/css/components.css"),
    "utf8",
  );
}

function component(name: string): string {
  return readFileSync(
    resolve(process.cwd(), `src/shared/components/${name}.tsx`),
    "utf8",
  );
}

/** The declarations of one rule, as a map. */
function rule(css: string, selector: string): Record<string, string> {
  const body = new RegExp(
    `(?:^|\\n|,\\s*)${selector.replace(".", "\\.")}\\s*(?:,[^{]*)?\\{([^}]*)\\}`,
  ).exec(css);
  if (!body) throw new Error(`${selector} was not found in the prototype`);

  return Object.fromEntries(
    (body[1] ?? "")
      .split(";")
      .map((declaration) => declaration.split(":"))
      .filter((pair) => pair.length >= 2)
      .map(([property, ...value]) => [
        (property ?? "").trim(),
        value.join(":").trim(),
      ]),
  );
}

describe("the button, against the prototype's .btn", () => {
  const css = prototypeCss();
  const button = component("Button");

  it.each([
    [".btn", "min-height", "40px", "min-h-10"],
    [".btn-sm", "min-height", "32px", "min-h-8"],
    [".btn-lg", "min-height", "48px", "min-h-12"],
  ])(
    "%s is %s: %s, so the component says %s",
    (selector, property, value, utility) => {
      expect(rule(css, selector)[property]).toBe(value);
      expect(button).toContain(utility);
    },
  );

  it.each([
    [".btn", "--text-sm", "text-sm"],
    [".btn-sm", "--text-xs", "text-xs"],
    [".btn-lg", "--text-base", "text-base"],
  ])(
    "%s is set in %s, so the component says %s",
    (selector, token, utility) => {
      expect(rule(css, selector)["font-size"]).toBe(`var(${token})`);
      expect(button).toContain(utility);
    },
  );

  it("keeps the large button's larger radius", () => {
    // The one that had drifted. Every size carried the medium radius, so the
    // call to action on the sign-in screen was squarer than the design.
    expect(rule(css, ".btn")["border-radius"]).toBe("var(--r-md)");
    expect(rule(css, ".btn-lg")["border-radius"]).toBe("var(--r-lg)");
    expect(rule(css, ".btn-sm")["border-radius"]).toBe("var(--r-sm)");

    expect(button).toContain("rounded-md");
    expect(button).toContain("rounded-lg");
    expect(button).toContain("rounded-sm");
  });
});

describe("the input, against the prototype's .input", () => {
  const declarations = rule(prototypeCss(), ".input");
  const input = component("Input");

  it("is the small type step, not the base one", () => {
    // The drift that made every field in the product two pixels larger than
    // the design, on every screen, without anything failing.
    expect(declarations["font-size"]).toBe("var(--text-sm)");
    expect(input).toContain("text-sm");
    expect(input).not.toContain("text-base");
  });

  it("is 40px tall with 8px by 12px of padding", () => {
    expect(declarations["min-height"]).toBe("40px");
    expect(declarations.padding).toBe("8px 12px");

    expect(input).toContain("min-h-10");
    expect(input).toContain("px-3");
    expect(input).toContain("py-2");
  });

  it("uses the stronger of the two border tokens", () => {
    expect(declarations.border).toContain("--border-strong");
    // Written split so this file does not itself trip the utility guard, which
    // reads every source file for colour classes and cannot tell prose from
    // markup.
    expect(input).toContain(["border", "border", "strong"].join("-"));
  });
});
