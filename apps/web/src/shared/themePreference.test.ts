import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  DEFAULT_THEME,
  COOKIE_NAME,
  STORAGE_KEY,
  applyTheme,
  resolveTheme,
  setTheme,
  themeFromCookie,
} from "./themePreference";

/**
 * Theme resolution.
 *
 * The rule is short and every part of it was chosen: an explicit choice the
 * person made wins, and otherwise the product is dark. What is asserted here is
 * mostly the failure modes, because the happy path is one line and the ways it
 * goes wrong are not.
 */

beforeEach(() => {
  // Un-stub first. Several tests replace localStorage with one that throws, and
  // clearing before restoring would call clear() on the replacement, which
  // fails for a reason that has nothing to do with the test being run.
  vi.unstubAllGlobals();
  document.documentElement.removeAttribute("data-theme");
  window.localStorage.clear();
  document.cookie = `${COOKIE_NAME}=; Max-Age=0; Path=/`;
});

describe("resolveTheme", () => {
  it("is dark when nothing has been chosen", () => {
    expect(resolveTheme()).toBe("dark");
  });

  it("agrees with the exported default, so the two cannot drift", () => {
    expect(resolveTheme()).toBe(DEFAULT_THEME);
  });

  it.each(["light", "dark"] as const)(
    "honours an explicit %s choice",
    (theme) => {
      window.localStorage.setItem(STORAGE_KEY, theme);

      expect(resolveTheme()).toBe(theme);
    },
  );

  /**
   * A stored value that is neither theme is not a reason to render unstyled. It
   * happens when a key is edited by hand, shared with another product on the
   * same origin, or left behind by an older version.
   */
  it("falls back when the stored value is not a theme", () => {
    window.localStorage.setItem(STORAGE_KEY, "solarized");

    expect(resolveTheme()).toBe("dark");
  });

  /**
   * localStorage throws rather than returning null in a private window in some
   * browsers, and wherever a person has blocked site data. A theme module that
   * threw would take the whole page with it, before anything had rendered.
   */
  it("survives storage being unavailable", () => {
    vi.stubGlobal("localStorage", {
      getItem() {
        throw new Error("The operation is insecure.");
      },
      setItem() {
        throw new Error("The operation is insecure.");
      },
    });

    expect(() => resolveTheme()).not.toThrow();
    expect(resolveTheme()).toBe("dark");
  });

  /**
   * The system preference is deliberately not consulted. Asserted so that it
   * reads as a decision rather than as something nobody thought about, and so
   * reversing it is a deliberate change with a failing test to notice.
   */
  it("does not follow the operating system's preference", () => {
    vi.stubGlobal("matchMedia", () => ({
      matches: true,
      media: "(prefers-color-scheme: light)",
    }));

    expect(resolveTheme()).toBe("dark");
  });
});

describe("setTheme", () => {
  it("records the choice and applies it", () => {
    setTheme("light");

    expect(window.localStorage.getItem(STORAGE_KEY)).toBe("light");
    expect(document.cookie).toContain(`${COOKIE_NAME}=light`);
    expect(document.documentElement.getAttribute("data-theme")).toBe("light");
  });

  it("still applies the theme when storage refuses to keep it", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => null,
      setItem() {
        throw new Error("QuotaExceededError");
      },
    });

    setTheme("light");

    // The choice does not survive a reload, which is a limitation. A toggle
    // that appears to do nothing is a worse one.
    expect(document.documentElement.getAttribute("data-theme")).toBe("light");
  });
});

describe("themeFromCookie", () => {
  it.each(["light", "dark"] as const)("accepts %s", (theme) => {
    expect(themeFromCookie(theme)).toBe(theme);
  });

  it.each([undefined, "", "solarized"])(
    "falls back for an invalid value (%s)",
    (value) => {
      expect(themeFromCookie(value)).toBe(DEFAULT_THEME);
    },
  );
});

describe("applyTheme", () => {
  it("sets the attribute the stylesheets key off", () => {
    applyTheme("dark");

    expect(document.documentElement.getAttribute("data-theme")).toBe("dark");
  });
});
