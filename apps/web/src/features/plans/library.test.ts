import { describe, expect, it } from "vitest";

import type { PlanVersion } from "./api";
import { groupByReference, stepBlockedReason, stepsFor } from "./library";

/**
 * Grouping versions into plans, and deciding what can be done to one.
 *
 * The distinction most of this file protects: the newest version of a plan is
 * not the version candidates are sitting. A screen that showed an unfinished
 * draft as "the plan" would tell an administrator their edit was live.
 */

const viewer = "00000000-0000-7000-8000-00000000u001";
const colleague = "00000000-0000-7000-8000-00000000u002";

function version(overrides: Partial<PlanVersion> = {}): PlanVersion {
  return {
    plan_id: "00000000-0000-7000-8000-0000000000f1",
    reference: "plan/acme-screen",
    version: "1.0.0",
    digest: "sha256:aaa",
    status: "published",
    template: false,
    drafted_by: colleague,
    drafted_at: "2026-09-01T10:00:00Z",
    ...overrides,
  } as PlanVersion;
}

describe("grouping versions into plans", () => {
  /**
   * The failure this exists to prevent. A published 2.0.0 that every campaign
   * resolves, and a draft 2.1.0 somebody is still writing, are two different
   * answers to "what is this plan", and only one of them is what candidates
   * are sitting.
   */
  it("keeps what is in use apart from what is in progress", () => {
    const groups = groupByReference([
      version({ version: "2.1.0", status: "draft", digest: "sha256:new" }),
      version({ version: "2.0.0", status: "published", digest: "sha256:old" }),
    ]);

    expect(groups).toHaveLength(1);
    expect(groups[0]?.published?.version).toBe("2.0.0");
    expect(groups[0]?.inProgress.map((entry) => entry.version)).toEqual([
      "2.1.0",
    ]);
  });

  it("keeps every version as history, newest first", () => {
    const groups = groupByReference([
      version({ version: "2.1.0", status: "draft" }),
      version({ version: "2.0.0", status: "published" }),
      version({ version: "1.0.0", status: "deprecated" }),
    ]);

    expect(groups[0]?.history.map((entry) => entry.version)).toEqual([
      "2.1.0",
      "2.0.0",
      "1.0.0",
    ]);
  });

  it("has no published version for a plan that has never been published", () => {
    const groups = groupByReference([version({ status: "draft" })]);

    expect(groups[0]?.published).toBeUndefined();
    expect(groups[0]?.inProgress).toHaveLength(1);
  });

  /**
   * A retired version is not in progress. Showing it as such would put a plan
   * the workspace has withdrawn back in front of somebody as work to finish.
   */
  it("treats a retired version as history rather than as work", () => {
    const groups = groupByReference([
      version({ version: "1.0.0", status: "deprecated" }),
    ]);

    expect(groups[0]?.inProgress).toHaveLength(0);
    expect(groups[0]?.history).toHaveLength(1);
  });

  it("keeps the server's order, so a workspace's own plans come first", () => {
    const groups = groupByReference([
      version({ reference: "plan/acme-screen" }),
      version({ reference: "plan/shape_screen", template: true }),
    ]);

    expect(groups.map((group) => group.reference)).toEqual([
      "plan/acme-screen",
      "plan/shape_screen",
    ]);
    expect(groups[1]?.template).toBe(true);
  });

  it("takes the most recent publication when there are several", () => {
    // The list arrives newest first, so the first published version seen is
    // the one a campaign opening now would pin.
    const groups = groupByReference([
      version({ version: "2.0.0", status: "published", digest: "sha256:new" }),
      version({ version: "1.0.0", status: "published", digest: "sha256:old" }),
    ]);

    expect(groups[0]?.published?.version).toBe("2.0.0");
  });
});

describe("what can be done to a version", () => {
  /**
   * Only the step the server would accept. Offering a button that is refused
   * teaches somebody that the buttons are suggestions.
   */
  it("offers one step per state, and the right one", () => {
    expect(stepsFor(version({ status: "draft" }), viewer)).toEqual(["submit"]);
    expect(stepsFor(version({ status: "validating" }), viewer)).toEqual([
      "approve",
    ]);
    expect(stepsFor(version({ status: "approved" }), viewer)).toEqual([
      "publish",
    ]);
    expect(stepsFor(version({ status: "published" }), viewer)).toEqual([
      "retire",
    ]);
  });

  /**
   * The registry refuses a publish whose actor drafted the version. A button
   * that is always refused for the one person most likely to press it is worse
   * than no button, so it is not offered and the reason is said instead.
   */
  it("does not offer publication to the person who wrote it", () => {
    const mine = version({ status: "approved", drafted_by: viewer });

    expect(stepsFor(mine, viewer)).toEqual([]);
    expect(stepBlockedReason(mine, viewer)).toMatch(
      /somebody else publishes it/i,
    );
  });

  it("offers publication to somebody who did not write it", () => {
    const theirs = version({ status: "approved", drafted_by: colleague });

    expect(stepsFor(theirs, viewer)).toEqual(["publish"]);
    expect(stepBlockedReason(theirs, viewer)).toBeNull();
  });

  it("offers nothing on a platform template, and says why", () => {
    const template = version({ template: true, status: "published" });

    expect(stepsFor(template, viewer)).toEqual([]);
    expect(stepBlockedReason(template, viewer)).toMatch(
      /nobody can change it/i,
    );
  });

  it("offers nothing on a retired version, and says why", () => {
    const retired = version({ status: "deprecated" });

    expect(stepsFor(retired, viewer)).toEqual([]);
    expect(stepBlockedReason(retired, viewer)).toMatch(/stay explicable/i);
  });

  /**
   * An absent button with no explanation reads as a bug. Every state that
   * offers nothing has to say something, or somebody will conclude the screen
   * is broken and go looking for another way.
   */
  it("says something wherever it offers nothing", () => {
    const states: PlanVersion["status"][] = [
      "draft",
      "validating",
      "approved",
      "published",
      "deprecated",
    ];
    for (const status of states) {
      const entry = version({ status, drafted_by: viewer, template: false });
      if (stepsFor(entry, viewer).length === 0) {
        expect(stepBlockedReason(entry, viewer)).not.toBeNull();
      }
    }
  });
});
