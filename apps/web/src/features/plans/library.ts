import type { PlanVersion } from "./api";

/**
 * Grouping a flat list of versions into the plans a person thinks in.
 *
 * The distinction this exists for: the newest version of a plan is not the
 * version candidates are sitting. A reference can have a published 2.0.0 that
 * every campaign resolves and a draft 2.1.0 somebody is still working on, and
 * a screen that showed "2.1.0" as the plan would tell an administrator their
 * unfinished edit was live.
 *
 * So a plan has two answers and both are shown: what is in use, and what is in
 * progress.
 */

export interface PlanGroup {
  reference: string;
  template: boolean;
  /** The version campaigns resolve, if any has been published. */
  published?: PlanVersion;
  /** Versions past the published one: drafts, submissions, approvals. */
  inProgress: PlanVersion[];
  /** Every version, newest first, for the history a person can open. */
  history: PlanVersion[];
}

/** Which lifecycle steps a version can take next. */
export type LifecycleStep = "submit" | "approve" | "publish" | "retire";

/**
 * Groups versions by the plan they belong to.
 *
 * The server returns a workspace's own plans before the platform's templates,
 * and versions newest first within a reference. Both orders are preserved: an
 * administrator's own work comes first, and the newest version of anything is
 * the one they were most recently looking at.
 */
export function groupByReference(versions: PlanVersion[]): PlanGroup[] {
  const groups: PlanGroup[] = [];
  const byReference = new Map<string, PlanGroup>();

  for (const version of versions) {
    let group = byReference.get(version.reference);
    if (!group) {
      group = {
        reference: version.reference,
        template: version.template,
        inProgress: [],
        history: [],
      };
      byReference.set(version.reference, group);
      groups.push(group);
    }
    group.history.push(version);

    // The first published version encountered wins, and the list arrives
    // newest first, so this is the most recent publication: the one a campaign
    // opening now would pin.
    if (version.status === "published" && !group.published) {
      group.published = version;
    } else if (
      version.status !== "published" &&
      version.status !== "deprecated"
    ) {
      group.inProgress.push(version);
    }
  }

  return groups;
}

/**
 * What can be done to a version next.
 *
 * Only the step the server would accept. Offering a button that is refused
 * teaches somebody that the buttons are suggestions, and the refusal they
 * would meet says nothing they could have known beforehand.
 *
 * Publication is deliberately not offered to the person who drafted it: the
 * registry refuses that anyway, and a button that is always refused for the
 * one person most likely to press it is worse than no button.
 */
export function stepsFor(
  version: PlanVersion,
  viewerId: string,
): LifecycleStep[] {
  if (version.template) {
    // Every workspace reads the platform's plans and none owns one.
    return [];
  }
  switch (version.status) {
    case "draft":
      return ["submit"];
    case "validating":
      return ["approve"];
    case "approved":
      return version.drafted_by === viewerId ? [] : ["publish"];
    case "published":
      return ["retire"];
    default:
      return [];
  }
}

/**
 * Why a version offers no next step, for the person looking at it.
 *
 * An absent button with no explanation reads as a bug. The two cases that need
 * saying are a template, which is nobody's to change, and an approved version
 * waiting on somebody who did not write it.
 */
export function stepBlockedReason(
  version: PlanVersion,
  viewerId: string,
): string | null {
  if (version.template) {
    return "Maintained by Prepeet and shared by every workspace, so nobody can change it. Start a plan of your own from it instead.";
  }
  if (version.status === "approved" && version.drafted_by === viewerId) {
    return "You wrote this version, so somebody else publishes it. That separation is what makes a published plan a decision two people made.";
  }
  if (version.status === "deprecated") {
    return "Retired. Kept so the interviews it ran stay explicable, and never used for a new campaign.";
  }
  return null;
}

/** What a step does, in words a person reads before pressing it. */
export const STEP_LABELS: Record<
  LifecycleStep,
  { action: string; effect: string }
> = {
  submit: {
    action: "Send for review",
    effect:
      "Hands this version to a colleague. It stops being yours to keep editing, and nothing about it is live yet.",
  },
  approve: {
    action: "Approve",
    effect:
      "Says this version is ready. It is checked again first, because the roles it was written against may have changed since.",
  },
  publish: {
    action: "Publish",
    effect:
      "New campaigns will use this version. Interviews already running keep the version they started on.",
  },
  retire: {
    action: "Retire",
    effect:
      "Takes it out of use for new campaigns and keeps it, so the interviews it ran stay explicable. Refused while a campaign is still running on it.",
  },
};
