import { isValidElement } from "react";
import type { ReactElement, ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { COOKIE_NAME, DEFAULT_THEME } from "@/shared/themePreference";

let themeCookie: string | undefined;

vi.mock("next/headers", () => ({
  cookies: vi.fn(async () => ({
    get: (name: string) =>
      name === COOKIE_NAME && themeCookie !== undefined
        ? { name, value: themeCookie }
        : undefined,
  })),
}));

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
    themeCookie = undefined;
    const layout = await import("./layout");
    const rendered = await layout.default({ children: null });

    expect(rendered.props["data-theme"]).toBe(DEFAULT_THEME);
    expect(rendered.props.lang).toBe("en-GB");
  });

  it("renders a valid selected theme directly from the request cookie", async () => {
    themeCookie = "light";
    const layout = await import("./layout");
    const rendered = await layout.default({ children: null });

    expect(rendered.props["data-theme"]).toBe("light");
  });

  /**
   * Browser extensions write attributes onto the body element before React
   * hydrates, and React reports each one as a mismatch it did not cause.
   * suppressHydrationWarning does not inherit, so the html element's does not
   * cover this.
   */
  it("tolerates the attributes browser extensions add to the body", async () => {
    const layout = await import("./layout");
    const rendered = await layout.default({ children: null });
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
    const rendered = await layout.default({ children: null });
    const body = childrenOf(rendered).find((node) => node.type === "body");

    expect(Object.keys(body?.props ?? {}).sort()).toEqual([
      "children",
      "suppressHydrationWarning",
    ]);
  });

  it("falls back when the request cookie has been tampered with", async () => {
    themeCookie = "solarized";
    const layout = await import("./layout");
    const rendered = await layout.default({ children: null });

    expect(rendered.props["data-theme"]).toBe(DEFAULT_THEME);
  });

  it("does not render an executable script in the React tree", async () => {
    const layout = await import("./layout");
    const rendered = await layout.default({ children: null });

    expect(findElement(rendered, "script")).toBe(false);
  });
});

function findElement(node: unknown, type: string): boolean {
  if (!node || typeof node !== "object") return false;

  const element = node as {
    type?: unknown;
    props?: Record<string, unknown>;
  };
  if (element.type === type) return true;

  const children = element.props?.children;
  for (const child of Array.isArray(children) ? children : [children]) {
    if (findElement(child, type)) return true;
  }
  return false;
}
