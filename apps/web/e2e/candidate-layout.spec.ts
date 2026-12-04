import { expect, test } from "./fixtures";
import { interviewIn, responses, SESSION_ID } from "./candidate-fixtures";

/**
 * A11Y-07's third box: no candidate surface scrolls horizontally at 320px.
 *
 * layout.spec.ts measures the public screens and shell.spec.ts the frame
 * around the signed-in ones. Neither measured what a candidate actually
 * reads once signed in: the dashboard, the wizard, the prepare screen,
 * results, coaching, progress and the profile. Those are the dense screens,
 * with competency names, quotes and transcripts in them, and the ones a
 * candidate on a phone spends their time on.
 *
 * The API is answered by candidate-fixtures.ts, with every string at the
 * longest plausible length. Each surface is visited at both widths the
 * harness runs; the narrow project is the one the box is about, and the
 * desktop one catches a fixed width that only fails when there is room.
 */

/** Where each surface lives, and the state its session is read in. */
const surfaces: {
  route: string;
  state?: string;
  ready: RegExp;
  /** A write the screen makes on arrival, answered as given. */
  writes?: Record<string, { status: number; body: unknown }>;
}[] = [
  // The live room cannot be measured talking to an interviewer: that needs
  // a media server and an agent, which a layout test should not. What it can
  // be measured in is the state a candidate lands on with no room to join,
  // which is also the one a phone on a train reaches most often.
  {
    route: `/session/${SESSION_ID}`,
    state: "ready",
    ready: /interview/i,
    writes: {
      [`/interviews/${SESSION_ID}/resume`]: {
        status: 409,
        body: {
          code: "SESSION_NOT_RESUMABLE",
          message: "No interview is in flight to resume.",
        },
      },
    },
  },
  { route: "/dashboard", ready: /practice/i },
  { route: "/practice", ready: /practice/i },
  { route: "/practice/new", ready: /discipline|role/i },
  { route: "/profile", ready: /evidence bank/i },
  { route: "/progression", ready: /progress|readiness/i },
  { route: "/skills", ready: /skill|competenc/i },
  { route: "/goals", ready: /goal/i },
  {
    route: `/session/${SESSION_ID}/prepare`,
    state: "ready",
    ready: /consent/i,
  },
  {
    route: `/session/${SESSION_ID}/complete`,
    state: "review_ready",
    ready: /interview|session/i,
  },
  {
    route: `/session/${SESSION_ID}/results`,
    state: "review_ready",
    ready: /debugging/i,
  },
  {
    route: `/session/${SESSION_ID}/review`,
    state: "review_ready",
    ready: /contained the problem/i,
  },
  {
    route: `/session/${SESSION_ID}/delivery`,
    state: "review_ready",
    ready: /delivery/i,
  },
];

/** Answers every API request from the fixtures, and notes what it could not. */
async function candidateApi(
  page: import("@playwright/test").Page,
  sessionState: string,
  writes: Record<string, { status: number; body: unknown }> = {},
): Promise<string[]> {
  const unanswered: string[] = [];
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname.replace(/^\/api\/v1/, "");
    const write = writes[path];
    if (request.method() !== "GET" && write) {
      await route.fulfill({
        status: write.status,
        contentType: "application/json",
        body: JSON.stringify(write.body),
      });
      return;
    }
    if (request.method() !== "GET") {
      // Nothing on these screens writes on arrival; a write here is a
      // control the test did not press, so it is answered without effect.
      await route.fulfill({ status: 204 });
      return;
    }
    const body =
      path === `/interviews/${SESSION_ID}`
        ? interviewIn(sessionState)
        : responses[path];
    if (body === undefined) {
      unanswered.push(path);
      await route.fulfill({
        status: 404,
        contentType: "application/json",
        body: JSON.stringify({ code: "NOT_FOUND", message: "not stubbed" }),
      });
      return;
    }
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(body),
    });
  });
  return unanswered;
}

async function horizontalOverflow(page: import("@playwright/test").Page) {
  return page.evaluate(() => {
    let worst = { selector: "", right: 0 };
    for (const node of Array.from(
      document.querySelectorAll<HTMLElement>("main *"),
    )) {
      const right = node.getBoundingClientRect().right;
      if (right > worst.right) {
        worst = {
          selector: `${node.tagName.toLowerCase()}${
            node.className ? `.${String(node.className).split(" ")[0]}` : ""
          } "${(node.textContent ?? "").trim().slice(0, 40)}"`,
          right,
        };
      }
    }
    return {
      scrollWidth: document.documentElement.scrollWidth,
      clientWidth: document.documentElement.clientWidth,
      widest: worst,
    };
  });
}

test.describe("candidate surfaces", () => {
  for (const surface of surfaces) {
    test(`${surface.route} does not scroll horizontally`, async ({ page }) => {
      const unanswered = await candidateApi(
        page,
        surface.state ?? "review_ready",
        surface.writes,
      );
      await page.goto(surface.route);
      await expect(page.getByRole("main")).toContainText(surface.ready);
      // Let every query settle, so the measurement is of the populated
      // screen rather than its loading state.
      await page.waitForLoadState("networkidle");

      const { scrollWidth, clientWidth, widest } =
        await horizontalOverflow(page);
      expect(
        scrollWidth,
        `document is ${scrollWidth}px in a ${clientWidth}px viewport; widest is ${widest.selector} ending at ${widest.right}px`,
      ).toBeLessThanOrEqual(clientWidth);
      expect(
        unanswered,
        "the screen asked for something the fixtures do not answer",
      ).toEqual([]);
    });
  }
});
