import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { axe } from "vitest-axe";

import type { ShellUser } from "./AppShell";
import { AppShell } from "./AppShell";

/**
 * The application shell.
 *
 * Navigation, the workspace switcher, and signing out. What is asserted is what
 * a person depends on: that they can reach every destination they hold, that
 * they are not offered ones they do not, and that the structure assistive
 * technology navigates by is present on every page.
 */

const signOut = vi.fn();
const switchTenant = vi.fn();
const push = vi.fn();

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push }),
  usePathname: () => "/practice",
}));

beforeEach(() => {
  signOut.mockReset();
  signOut.mockResolvedValue(undefined);
  switchTenant.mockReset();
  switchTenant.mockResolvedValue(undefined);
  push.mockReset();
});

const candidate: ShellUser = {
  email: "daniel.okonkwo@example.com",
  firstName: "Daniel",
  lastName: "Okonkwo",
  activeTenantId: null,
  memberships: [],
  capabilities: ["candidate.practice.read_own", "session.create_practice"],
};

const recruiter: ShellUser = {
  ...candidate,
  activeTenantId: "t-northwind",
  memberships: [
    {
      tenantId: "t-northwind",
      tenantName: "Northwind Recruiting",
      status: "active",
    },
    { tenantId: "t-orbital", tenantName: "Orbital Labs", status: "active" },
  ],
  capabilities: [
    "candidate.practice.read_own",
    "campaign.read",
    "invitation.read",
    // The real recruiter bundle grants reading the member list, not
    // managing it - and reading is what reveals the destination.
    "tenant.member_read",
  ],
};

function renderShell(user: ShellUser = candidate) {
  return render(
    <AppShell user={user} onSignOut={signOut} onSwitchTenant={switchTenant}>
      <h1>Practice</h1>
    </AppShell>,
  );
}

describe("AppShell", () => {
  it("renders the page inside the main landmark", () => {
    renderShell();

    expect(screen.getByRole("main")).toContainElement(
      screen.getByRole("heading", { level: 1 }),
    );
  });

  /**
   * The skip link is the first thing a keyboard user meets and is invisible
   * until focused, which is why it is the control most often left broken.
   */
  it("offers a skip link to the content", () => {
    renderShell();

    expect(
      screen.getByRole("link", { name: /skip to main content/i }),
    ).toHaveAttribute("href", "#main-content");
  });

  it("names its navigation, so it can be skipped rather than walked", () => {
    renderShell();

    expect(
      screen.getByRole("navigation", { name: /main/i }),
    ).toBeInTheDocument();
  });

  // ───────────────────────────────────────────── what is offered

  it("offers a candidate their own practice", () => {
    renderShell();

    expect(screen.getByRole("link", { name: "Sessions" })).toBeInTheDocument();
  });

  it("does not offer a candidate a recruiter's destinations", () => {
    renderShell();

    expect(
      screen.queryByRole("link", { name: "Campaigns" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Members" }),
    ).not.toBeInTheDocument();
  });

  it("offers a recruiter what their capabilities allow", () => {
    renderShell(recruiter);

    expect(screen.getByRole("link", { name: "Campaigns" })).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Invitations" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Members" })).toBeInTheDocument();
  });

  /**
   * Held capabilities decide, not membership. Somebody in a workspace without
   * the capability for a destination is not offered it, which is the difference
   * between a role-driven menu and a capability-driven one.
   */
  it("offers only what is held, not everything the workspace has", () => {
    renderShell({ ...recruiter, capabilities: ["campaign.read"] });

    expect(screen.getByRole("link", { name: "Campaigns" })).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Members" }),
    ).not.toBeInTheDocument();
  });

  it("marks the destination currently open", () => {
    renderShell();

    expect(screen.getByRole("link", { name: "Sessions" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  // ───────────────────────────────────────────── the workspace

  it("offers the switcher to somebody in more than one workspace", () => {
    renderShell(recruiter);

    expect(
      screen.getByRole("combobox", { name: /workspace/i }),
    ).toBeInTheDocument();
  });

  it("does not offer the switcher to somebody in none", () => {
    renderShell();

    expect(
      screen.queryByRole("combobox", { name: /workspace/i }),
    ).not.toBeInTheDocument();
  });

  // ───────────────────────────────────────────── signing out

  it("offers a way to sign out", () => {
    renderShell();

    expect(
      screen.getByRole("button", { name: /sign out/i }),
    ).toBeInTheDocument();
  });

  it("signs out and sends the person to the sign-in screen", async () => {
    renderShell();

    await userEvent.click(screen.getByRole("button", { name: /sign out/i }));

    await waitFor(() => expect(signOut).toHaveBeenCalledOnce());
    expect(push).toHaveBeenCalledWith("/login");
  });

  /**
   * A failed sign-out still leaves the person believing they signed out, so the
   * safe thing is to send them away regardless: the session is revoked server
   * side or it is not, and staying on an authenticated screen is the worse of
   * the two outcomes.
   */
  it("sends the person away even when signing out failed", async () => {
    signOut.mockRejectedValue(new Error("network"));
    renderShell();

    await userEvent.click(screen.getByRole("button", { name: /sign out/i }));

    await waitFor(() => expect(push).toHaveBeenCalledWith("/login"));
  });

  it("names who is signed in, so a shared machine shows whose session it is", () => {
    renderShell();

    expect(screen.getByText("Daniel Okonkwo")).toBeInTheDocument();
    // And the address beneath it, because on a shared machine the question is
    // which account this is and a name does not answer it.
    expect(screen.getByText("daniel.okonkwo@example.com")).toBeInTheDocument();
  });

  /**
   * Two of the four paths that create an account never have a name to give,
   * so an account without one is ordinary rather than broken. It falls back
   * to the address rather than showing a blank row.
   */
  it("falls back to the address for somebody nobody has named", () => {
    renderShell({ ...candidate, firstName: "", lastName: "" });

    expect(screen.getByText("daniel.okonkwo@example.com")).toBeInTheDocument();
    expect(screen.getByTestId("shell-initials")).toHaveTextContent("DA");
  });

  /*
   * The menu below 1024px. The sidebar is off-canvas there, so these controls
   * are the only way to reach any destination on a phone; untested, a menu that
   * opens and cannot be closed is invisible to every other test in this file,
   * because they all render wide enough for the sidebar to be present anyway.
   */
  describe("the small-screen menu", () => {
    it("opens, and says so to assistive technology", async () => {
      renderShell();
      const toggle = screen.getByRole("button", { name: "Menu" });

      expect(toggle).toHaveAttribute("aria-expanded", "false");
      await userEvent.click(toggle);

      expect(
        screen.getByRole("button", { name: "Close menu" }),
      ).toHaveAttribute("aria-expanded", "true");
    });

    it("closes when the scrim outside it is tapped", async () => {
      const { container } = renderShell();
      await userEvent.click(screen.getByRole("button", { name: "Menu" }));

      // The scrim is deliberately unnamed and aria-hidden, because it repeats
      // the close button rather than adding a destination, so there is no role
      // to query it by. Tapping outside the menu is a habit people arrive with
      // and the reason it exists at all.
      const scrim = container.querySelector('[aria-hidden="true"].fixed');
      expect(scrim).not.toBeNull();
      await userEvent.click(scrim as Element);

      expect(screen.getByRole("button", { name: "Menu" })).toHaveAttribute(
        "aria-expanded",
        "false",
      );
    });

    it("closes when a destination is chosen, so the page it opened is visible", async () => {
      renderShell();
      await userEvent.click(screen.getByRole("button", { name: "Menu" }));

      // Named exactly: the brand link now carries the workspace line beneath
      // the wordmark, which for a candidate reads "Practice workspace", so a
      // loose match finds two links and neither is the destination.
      await userEvent.click(screen.getByRole("link", { name: "Sessions" }));

      expect(screen.getByRole("button", { name: "Menu" })).toHaveAttribute(
        "aria-expanded",
        "false",
      );
    });
  });

  it("has no accessibility violations", async () => {
    const { container } = renderShell(recruiter);

    expect(await axe(container)).toHaveNoViolations();
  });
});

/**
 * What the shell looked like, and why that was a defect rather than a taste.
 *
 * The prototype's sidebar carries an icon on every destination, the workspace
 * under the wordmark, and a person's name over their role. The port had a
 * column of unadorned text links and a raw email address above a Sign out
 * button, so the one piece of chrome present on every signed-in screen was also
 * the least finished thing on it.
 *
 * The topbar was worse: empty apart from the workspace switcher, which left a
 * 60px rule across the top of every page holding nothing. It now says where you
 * are and carries the theme control, which the signed-in product did not have
 * at all: the toggle existed only on the marketing and sign-in screens, so
 * somebody who signed in could not change the theme again.
 */
describe("what the shell shows", () => {
  it("gives every destination its icon", () => {
    const { container } = renderShell(recruiter);

    const links = [...container.querySelectorAll('nav[aria-label="Main"] a')];
    expect(links.length).toBeGreaterThan(3);
    for (const link of links) {
      expect(
        link.querySelector("svg"),
        `${link.textContent} has no icon`,
      ).not.toBeNull();
    }
  });

  /** Decoration beside a word that already says it. */
  it("hides those icons from assistive technology", () => {
    const { container } = renderShell();

    for (const svg of container.querySelectorAll(
      'nav[aria-label="Main"] svg',
    )) {
      expect(svg).toHaveAttribute("aria-hidden", "true");
    }
  });

  it("says where you are, in the bar above the page", () => {
    renderShell();

    // usePathname is mocked to /practice, which is in the Practice group.
    const where = screen.getByTestId("shell-location");
    expect(where).toHaveTextContent("Your practice");
    expect(where).toHaveTextContent("Sessions");
  });

  it("carries the theme control, which no signed-in screen had", () => {
    renderShell();

    expect(
      screen.getByRole("button", { name: /switch to the (light|dark) theme/i }),
    ).toBeInTheDocument();
  });

  /**
   * The prototype puts the workspace under the wordmark. It is the answer to
   * "whose data am I looking at", which on a shared machine or a second
   * workspace is worth more than any other three words on the screen.
   */
  it("names the active workspace under the brand", () => {
    renderShell(recruiter);

    expect(screen.getByTestId("shell-workspace")).toHaveTextContent(
      "Northwind Recruiting",
    );
  });

  it("says practice rather than a workspace for somebody who belongs to none", () => {
    renderShell();

    expect(screen.getByTestId("shell-workspace")).toHaveTextContent(
      /practice/i,
    );
  });

  it("draws the person as a monogram beside their name", () => {
    renderShell();

    // One letter of each name. Two letters of the address is the fallback and
    // not the design: it produced a monogram of a credential rather than of a
    // person.
    expect(screen.getByTestId("shell-initials")).toHaveTextContent("DO");
    expect(screen.getByText("Daniel Okonkwo")).toBeInTheDocument();
  });
});
