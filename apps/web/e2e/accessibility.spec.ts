import AxeBuilder from "@axe-core/playwright";

import { expect, setTheme, test } from "./fixtures";

/**
 * Accessibility, as rendered.
 *
 * The jsdom suite already runs axe against every component, and that check is
 * blind to anything involving colour or layout: jsdom does not apply
 * stylesheets, so a colour set by a class comes back as the browser's default
 * and every contrast rule is skipped.
 *
 * This is the same tool with the stylesheets actually applied, which is where
 * contrast is decided.
 */

/** Every route worth checking. Each new screen is added here as it is ported. */
const routes = [
  // The front page, ported under WEB-06. It is the widest thing in the product
  // by a distance: a nine-by-four table, three-column grids and a hero laid out
  // side by side, all of which have to fold onto a phone.
  "/",
  "/login",
  // IAM-08's callback. Reached from a provider's redirect, so it is arrived at
  // from outside the product and lands on its failure state without a code,
  // which is what a truncated or copied callback link renders.
  "/auth/callback/google",
  "/register",
  // IAM-02's screens. The consume pages land on their invalid state without a
  // token, which is itself a state worth auditing: it is what a truncated
  // link renders.
  "/forgot-password",
  "/check-email",
  "/reset-password",
  "/verify-email",
  "/resend-verification",
  "/magic-link",
  "/otp",
  // WEB-05's destinations. The 404 sweep goes through a route that does not
  // exist, which is how everyone else will reach it too; the 500 boundary
  // cannot be reached by URL and is covered in the unit suite.
  "/access-denied",
  "/session-expired",
  "/no-workspace",
  "/this-route-does-not-exist",
] as const;

/**
 * WCAG 2.2 AA, which is what the product commits to.
 *
 * The tags matter: without them axe runs its full rule set including best
 * practices, and a suite that fails on advice rather than on obligations is one
 * people start ignoring.
 */
const standard = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

test.describe("accessibility", () => {
  for (const route of routes) {
    test(`${route} has no violations`, async ({ page }) => {
      await page.goto(route);

      const results = await new AxeBuilder({ page })
        .withTags(standard)
        .analyze();

      // The message names the rule and the element, because "3 violations" sends
      // whoever reads it back to the browser to find out what.
      expect(
        results.violations.map((v) => ({
          rule: v.id,
          impact: v.impact,
          help: v.help,
          nodes: v.nodes.map((n) => n.target.join(" ")),
        })),
      ).toEqual([]);
    });

    /**
     * Contrast in both themes, checked separately from the run above.
     *
     * The default is dark and that is what the run above sees, so light would
     * otherwise never be rendered by anything. A palette can satisfy every
     * token-level ratio and still fail here, because this measures what a text
     * node actually sits on rather than the pair somebody chose to check.
     */
    for (const theme of ["dark", "light"] as const) {
      test(`${route} has sufficient contrast in the ${theme} theme`, async ({
        page,
      }) => {
        await page.goto(route);
        await setTheme(page, theme);

        const results = await new AxeBuilder({ page })
          .withTags(standard)
          .include("body")
          .withRules(["color-contrast"])
          .analyze();

        expect(
          results.violations.flatMap((v) =>
            v.nodes.map((n) => ({
              element: n.target.join(" "),
              problem: n.failureSummary,
            })),
          ),
        ).toEqual([]);
      });
    }
  }

  /**
   * The skip link is the first thing a keyboard user meets and is invisible
   * until focused, which is exactly why it is the control most often left
   * broken: nobody sees it while building the page.
   */
  test("the skip link is reachable and moves focus", async ({ page }) => {
    await page.goto("/login");

    await page.keyboard.press("Tab");

    const focused = page.locator(":focus");
    await expect(focused).toHaveText(/skip to main content/i);

    await page.keyboard.press("Enter");
    await expect(page.locator("#main-content")).toBeVisible();
  });

  /**
   * A focus ring that is invisible is the same as no keyboard support for
   * anybody who cannot track focus by memory.
   */
  test("focused controls are visibly focused", async ({ page }) => {
    await page.goto("/login");

    const email = page.getByLabel(/email/i);
    await email.focus();

    const outline = await email.evaluate((node) => {
      const style = window.getComputedStyle(node);
      return {
        outlineWidth: style.outlineWidth,
        outlineStyle: style.outlineStyle,
        boxShadow: style.boxShadow,
      };
    });

    const visible =
      (outline.outlineStyle !== "none" && outline.outlineWidth !== "0px") ||
      (outline.boxShadow !== "none" && outline.boxShadow !== "");

    expect(visible, `focus styles were ${JSON.stringify(outline)}`).toBe(true);
  });

  /**
   * A11Y-01: the reduced-motion preference is honoured globally, so it is
   * honoured by every animation including whichever one is added last. The
   * blanket collapses durations rather than removing animations, which is
   * asserted on a real control's transition: per-component checks would
   * only ever cover the components somebody remembered.
   */
  test("reduced motion collapses every animation and transition", async ({
    page,
  }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto("/login");

    const durations = await page
      .getByRole("button", { name: /continue|sign in/i })
      .first()
      .evaluate((node) => {
        const style = window.getComputedStyle(node);
        return {
          transition: style.transitionDuration,
          animation: style.animationDuration,
        };
      });

    for (const duration of [
      ...durations.transition.split(", "),
      ...durations.animation.split(", "),
    ]) {
      expect(
        parseFloat(duration),
        JSON.stringify(durations),
      ).toBeLessThanOrEqual(0.01);
    }
  });
  /**
   * The hero's waveform, which is the one piece of motion on the marketing
   * page and the one somebody with vestibular sensitivity would notice first.
   *
   * Two things have to hold, and the second is the one that is easy to lose.
   * It stops, and what is left is the considered still rather than a row of
   * 6px stubs: the heights live on the elements and the animation only
   * overrides them while it runs, so stopping it reveals the resting frame
   * instead of the first keyframe.
   */
  test("the hero waveform stops, and rests at a shape worth looking at", async ({
    page,
  }) => {
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto("/");

    const bars = page.locator(".waveform-bar");
    await expect(bars.first()).toBeVisible();

    const measured = await bars.evaluateAll((nodes) =>
      nodes.map((node) => ({
        duration: window.getComputedStyle(node).animationDuration,
        height: node.getBoundingClientRect().height,
      })),
    );

    expect(measured.length).toBeGreaterThan(0);
    for (const bar of measured) {
      expect(parseFloat(bar.duration)).toBeLessThanOrEqual(0.01);
    }
    // Not all the same, and not all at the animation's floor.
    expect(
      new Set(measured.map((bar) => Math.round(bar.height))).size,
    ).toBeGreaterThan(1);
    expect(Math.max(...measured.map((bar) => bar.height))).toBeGreaterThan(6);
  });

  test("the hero waveform moves when motion is welcome", async ({ page }) => {
    // The other half of the pair. Everything above passes for a still that
    // never animates, which is exactly what the port shipped.
    await page.goto("/");

    const duration = await page
      .locator(".waveform-bar")
      .first()
      .evaluate((node) => {
        // The fixture freezes every animation so screenshots and contrast
        // reads are stable, which would make this assertion measure the
        // fixture rather than the product. Lifted here, deliberately and for
        // one element, because motion is the subject of this test.
        document
          .querySelectorAll("[data-test-stillness]")
          .forEach((style) => style.remove());
        return window.getComputedStyle(node).animationDuration;
      });

    expect(parseFloat(duration)).toBeGreaterThan(0.5);
  });
});
