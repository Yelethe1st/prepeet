import type { LucideIcon } from "lucide-react";
import {
  CirclePlay,
  Flag,
  LayoutDashboard,
  Layers,
  MailPlus,
  Settings,
  ShieldCheck,
  Target,
  TrendingUp,
  History,
  UserRound,
  UsersRound,
} from "lucide-react";

import type { Capability } from "@contracts/capabilities";

/**
 * What the application offers, and to whom.
 *
 * One configuration rather than a menu built into each surface, so the sidebar,
 * the mobile navigation and anything else that lists destinations agree without
 * being kept in step by hand.
 *
 * Every item is gated on a capability, and the capability names come from the
 * generated catalogue, so renaming one breaks this file at compile time rather
 * than silently hiding a menu item for everybody, forever.
 *
 * # What this is not
 *
 * It is not access control. The server authorises every request against the
 * same capabilities, so somebody who types an address they cannot use is
 * refused there. Filtering here exists so that nobody is offered a control that
 * will refuse them, which is a courtesy rather than a boundary. Treating it as a
 * boundary is how a product ends up with an unprotected endpoint behind a
 * hidden button.
 */

export interface NavigationItem {
  label: string;
  href: string;
  /**
   * The glyph beside the label, which the prototype gives every destination.
   *
   * Required rather than optional, because an optional one is the field that
   * gets left off the item added last, and a column of icons with one gap in it
   * reads as a broken image rather than as a deliberate omission. The names are
   * the prototype's own choices in shell.js where the destination corresponds.
   *
   * It is decoration in the accessibility sense: the label beside it says the
   * same thing, so the icon is hidden and never carries meaning on its own.
   */
  icon: LucideIcon;
  /** The capability that reveals this item. Every item has one. */
  capability: Capability;
}

export interface NavigationGroup {
  label: string;
  items: NavigationItem[];
}

/**
 * The destinations, in the order they are shown.
 *
 * Short, because most of the product is not built. An entry is added when the
 * screen it points at exists, so the navigation never offers a route that is not
 * there.
 */
export const NAVIGATION: readonly NavigationGroup[] = [
  {
    // The prototype's three candidate groups, in its own words: Prepare, Your
    // practice, Account. One group called "Practice" holding an item also
    // called "Practice" is what made the topbar read "Practice / Practice", and
    // it also put a CV and notification settings under the heading for practice
    // history.
    label: "Prepare",
    items: [
      {
        label: "Dashboard",
        href: "/dashboard",
        icon: LayoutDashboard,
        capability: "candidate.practice.read_own",
      },
      {
        // The prototype puts this in the sidebar as well as in every page
        // header, because starting a session is the thing the product is for
        // and it should never be more than one click away.
        label: "Start an interview",
        href: "/practice/new",
        icon: CirclePlay,
        capability: "session.create_practice",
      },
    ],
  },
  {
    label: "Your practice",
    items: [
      {
        label: "Sessions",
        href: "/practice",
        icon: History,
        capability: "candidate.practice.read_own",
      },
      {
        label: "Skills",
        href: "/skills",
        icon: Target,
        capability: "candidate.practice.read_own",
      },
      {
        label: "Progression",
        href: "/progression",
        icon: TrendingUp,
        capability: "candidate.practice.read_own",
      },
      {
        label: "Goals",
        href: "/goals",
        icon: Flag,
        capability: "candidate.practice.read_own",
      },
    ],
  },
  {
    label: "Account",
    items: [
      {
        label: "Profile and CV",
        href: "/profile",
        icon: UserRound,
        capability: "candidate.profile.read_own",
      },
      {
        // A copy, a correction or deletion, and where each request stands.
        // Its own capability rather than a practice one, because someone who
        // only ever screened for an employer holds the same right.
        label: "Your data",
        href: "/privacy/requests",
        icon: ShieldCheck,
        capability: "privacy.request_own",
      },
    ],
  },
  {
    label: "Recruiting",
    items: [
      {
        label: "Campaigns",
        href: "/campaigns",
        icon: Layers,
        capability: "campaign.read",
      },
      {
        label: "Invitations",
        href: "/invitations",
        icon: MailPlus,
        capability: "invitation.read",
      },
    ],
  },
  {
    label: "Workspace",
    items: [
      {
        label: "Members",
        href: "/workspace/members",
        icon: UsersRound,
        // member_read, not manage: a read-only member sees who belongs to
        // the workspace; the screen itself withholds the controls.
        capability: "tenant.member_read",
      },
      {
        label: "Settings",
        href: "/workspace/settings",
        icon: Settings,
        // The read capability, not manage. Every membership role may see how
        // the workspace is configured; only some may change it. Gating the
        // link on manage hid the page from the people TEN-01 is about, which
        // is the same 403 wearing a different hat.
        capability: "tenant.settings_read",
      },
    ],
  },
];

/**
 * locate names where somebody is, from the destination they are on.
 *
 * The prototype's topbar carries a breadcrumb, and the shell already holds the
 * only two facts one needs: which item matches the path, and which group it is
 * in. Deriving it here rather than passing it down from each page means a
 * screen cannot disagree with the navigation about where it is, and a new page
 * does not have to remember to say.
 *
 * The longest matching destination wins, so a nested route is named by the
 * section it belongs to rather than by whichever item happened to be declared
 * first. Nothing matches for a route with no navigation item, which is the
 * honest answer: the session screens are reached from a list rather than from
 * the sidebar, and inventing a crumb for them would put a destination in the
 * topbar that the sidebar does not offer.
 */
export function locate(
  pathname: string,
): { group: string; item: string } | null {
  let best: { group: string; item: string; length: number } | null = null;

  for (const group of NAVIGATION) {
    for (const item of group.items) {
      const matches =
        pathname === item.href || pathname.startsWith(`${item.href}/`);
      if (!matches) continue;
      if (best !== null && item.href.length <= best.length) continue;
      best = { group: group.label, item: item.label, length: item.href.length };
    }
  }

  return best === null ? null : { group: best.group, item: best.item };
}

/**
 * visibleNavigation returns the groups and items this session may be offered.
 *
 * A group whose items are all hidden is dropped rather than rendered empty: a
 * heading over nothing reads as something that failed to load, which sends
 * people to support for a screen that is working exactly as intended.
 */
export function visibleNavigation(held: readonly string[]): NavigationGroup[] {
  const holds = new Set(held);

  return NAVIGATION.map((group) => ({
    label: group.label,
    items: group.items.filter((item) => holds.has(item.capability)),
  })).filter((group) => group.items.length > 0);
}
