import { isValidElement } from "react";
import type { ReactElement, ReactNode } from "react";
import { describe, expect, it } from "vitest";

import { DEFAULT_THEME, themeScript } from "@/shared/themePreference";

/**
 * The document shell.
 *
 * Not rendered, because a root layout returns html and body and React Testing
 * Library cannot mount those into a document that already has them. What is
 * asserted instead is the pair of properties the layout exists to provide, both
 * of which are about what reaches the browser before any React runs.
 */
/** The direct children of an element, however React shaped them. */
function childrenOf(node: ReactElement): ReactElement[] {
  const children = (node.props as { children?: ReactNode }).children;
  if (children === undefined || children === null) {
    return [];
  }
  const list = Array.isArray(children) ? children : [children];
  return list.filter((child): child is ReactElement => isValidElement(child));
}

describe("the document shell", () => {
  it("carries the default theme in the markup the server sends", async () => {
    const layout = await import("./layout");
    const rendered = layout.default({ children: null });

    expect(rendered.props["data-theme"]).toBe(DEFAULT_THEME);
    expect(rendered.props.lang).toBe("en-GB");
  });

  /**
   * The script changes the attribute React rendered, which is its job. Without
   * this React reports the difference as a hydration mismatch and, in
   * development, logs an error on every load.
   */
  it("tells React the theme attribute will be corrected", async () => {
    const layout = await import("./layout");
    const rendered = layout.default({ children: null });

    expect(rendered.props.suppressHydrationWarning).toBe(true);
  });

  /**
   * Browser extensions write attributes onto the body element before React
   * hydrates, and React reports each one as a mismatch it did not cause.
   * suppressHydrationWarning does not inherit, so the html element's does not
   * cover this.
   */
  it("tolerates the attributes browser extensions add to the body", async () => {
    const layout = await import("./layout");
    const rendered = layout.default({ children: null });
    const body = childrenOf(rendered).find((node) => node.type === "body");

    expect(body).toBeDefined();
    expect(body?.props).toMatchObject({ suppressHydrationWarning: true });
  });

  /**
   * The price of the suppression above, kept at zero.
   *
   * Suppressing on an element hides genuine mismatches in that element's own
   * attributes. That is an acceptable trade only while body has none worth
   * checking. The day somebody puts a className, a data attribute or anything
   * derived from a date on it, a real bug there would go unreported and this
   * fails instead.
   */
  it("keeps the body element bare, which is what makes that safe", async () => {
    const layout = await import("./layout");
    const rendered = layout.default({ children: null });
    const body = childrenOf(rendered).find((node) => node.type === "body");

    expect(Object.keys(body?.props ?? {}).sort()).toEqual([
      "children",
      "suppressHydrationWarning",
    ]);
  });

  /**
   * The inline script is what avoids a flash of the wrong theme for anybody who
   * chose light. A layout that rendered the attribute and not the script would
   * look correct for the default and flash for everybody else.
   */
  it("inlines the theme script", async () => {
    const layout = await import("./layout");
    const rendered = layout.default({ children: null });

    const html = JSON.stringify(rendered);
    expect(html).toContain("prepeet.theme");
    expect(themeScript).toContain("prepeet.theme");
  });
});
