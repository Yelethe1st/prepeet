"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useState } from "react";
import type { ReactNode } from "react";

import { Button, Icon, ThemeToggle, Wordmark } from "@/shared/components";

import { TenantSwitcher } from "./TenantSwitcher";
import { locate, visibleNavigation } from "./navigation";

/**
 * The monogram in the sidebar: one letter of each name where there is a name.
 *
 * Two letters of the address is the fallback and not the design. It was the
 * whole of it until identities carried names, and it produced "UI" for
 * ui-review@ and "DA" for daniel.okonkwo@, which is a monogram of a credential
 * rather than of a person.
 *
 * The first letter of each half, because that is what a monogram is, and it is
 * why the name is stored as two fields: splitting one on a space to recover
 * them is where "van der Berg" gives "v".
 */
function initials(user: ShellUser): string {
  const first = user.firstName.trim()[0] ?? "";
  const last = user.lastName.trim()[0] ?? "";
  if (first !== "" || last !== "") {
    return (first + last).toUpperCase();
  }

  const local = user.email.split("@")[0] ?? user.email;
  const letters = local.replace(/[^a-zA-Z]/g, "");
  return (letters.slice(0, 2) || "?").toUpperCase();
}

/**
 * What to call somebody on screen: their name, or the address they signed in
 * with when nobody has said.
 */
export function displayName(user: {
  firstName: string;
  lastName: string;
  email: string;
}): string {
  const full = [user.firstName, user.lastName]
    .map((part) => part.trim())
    .filter((part) => part !== "")
    .join(" ");
  return full === "" ? user.email : full;
}

/**
 * What the shell needs to know about who is signed in.
 *
 * Declared here rather than imported from the auth feature, because a feature
 * importing another feature's types is how two features become one. The route
 * layout supplies it, which is the composition root's job: `app/` is allowed to
 * see everything, in the way `cmd/` is on the server.
 *
 * It is also less than the session carries. The shell needs an address to show,
 * workspaces to switch between and capabilities to render from, and nothing
 * else, so anything added to a session does not become something the shell can
 * quietly start depending on.
 */
export interface ShellUser {
  email: string;
  /** Empty when nobody has said, in which case the address stands in. */
  firstName: string;
  lastName: string;
  activeTenantId: string | null;
  memberships: { tenantId: string; tenantName: string; status: string }[];
  capabilities: string[];
}

export interface AppShellProps {
  user: ShellUser;
  onSignOut: () => Promise<void>;
  onSwitchTenant: (tenantId: string) => Promise<void>;
  /**
   * Something to say above the page, on every page: today, that the signed-in
   * address is not confirmed.
   *
   * A slot rather than a prop describing the condition, because deciding what
   * is worth a standing notice means knowing what verification is, and the
   * shell deliberately does not. The route group composes it, which is the
   * composition root's job and the one place allowed to see both features.
   */
  notice?: ReactNode;
  children: ReactNode;
}

/**
 * The application shell, ported from the admin screens in /screens.
 *
 * Sidebar, topbar and content, with the sidebar off-canvas below 1024px. The
 * class names and the responsive behaviour are the prototype's; what is here is
 * the part markup cannot express: which destinations this session is offered,
 * and what happens when it leaves.
 *
 * # Navigation is offered, never enforced
 *
 * The items come from the capabilities the session holds, so nobody is shown a
 * control that will refuse them. That is a courtesy and not a boundary: the
 * server authorises every request against the same capabilities, so somebody
 * typing an address they cannot use is refused there. Treating this as the
 * protection is how a product ends up with an unguarded endpoint behind a
 * hidden button.
 */
export function AppShell({
  user,
  onSignOut,
  onSwitchTenant,
  notice,
  children,
}: AppShellProps) {
  const router = useRouter();
  const pathname = usePathname();
  const [menuOpen, setMenuOpen] = useState(false);
  const [signingOut, setSigningOut] = useState(false);

  const groups = visibleNavigation(user.capabilities);
  const where = locate(pathname);
  const activeWorkspace =
    user.memberships.find(
      (membership) => membership.tenantId === user.activeTenantId,
    )?.tenantName ?? null;

  async function signOut() {
    if (signingOut) return;
    setSigningOut(true);

    try {
      await onSignOut();
    } catch {
      // Deliberately swallowed. Either the session was revoked or it was not,
      // and leaving somebody on an authenticated screen because the request
      // failed is the worse of the two outcomes: they believe they signed out.
      // The cookies are cleared by the response when there is one, and the next
      // request fails closed when there is not.
    } finally {
      router.push("/login");
    }
  }

  return (
    <div className="flex min-h-screen">
      <a className="skip-link" href="#main-content">
        Skip to main content
      </a>

      {/*
        The scrim closes the menu on a tap outside it. It is not focusable and
        carries no label, because it duplicates the close button rather than
        adding a destination, and announcing it would put an unnamed control in
        everybody's way.
      */}
      {menuOpen ? (
        <div
          className="fixed inset-0 z-[70] bg-overlay lg:hidden"
          onClick={() => setMenuOpen(false)}
          aria-hidden="true"
        />
      ) : null}

      {/*
        Off-canvas below lg, exactly as the prototype hides it below 1024px. If
        it did not move out of the way the content would be pushed off the right
        of a small screen and every page would be unusable rather than cramped.
      */}
      <aside
        className={[
          "fixed inset-y-0 left-0 z-[80] flex w-[min(84vw,300px)] flex-col",
          "border-r border-sidebar-border bg-sidebar-bg transition-transform",
          menuOpen ? "translate-x-0 shadow-lg" : "-translate-x-full",
          "lg:sticky lg:top-0 lg:h-screen lg:w-sidebar lg:translate-x-0 lg:shadow-none",
        ].join(" ")}
      >
        {/*
          `.sidebar-brand`: the mark, the wordmark, and the workspace under it.
          The workspace line is the answer to "whose data am I looking at",
          which on a shared machine or a second workspace is worth more than
          anything else in this column. Somebody who belongs to no workspace is
          in their own practice account, and it says that rather than going
          blank and leaving the wordmark looking short of a line.
        */}
        <Link
          className="flex h-topbar items-center gap-2.5 border-b border-sidebar-border px-4 text-fg no-underline"
          href="/"
        >
          <Wordmark />
          <span className="min-w-0">
            <span className="block text-[17px] font-bold tracking-[-0.02em]">
              Prepeet
            </span>
            <span
              className="block truncate text-2xs font-medium tracking-[0.02em] text-fg-3"
              data-testid="shell-workspace"
            >
              {activeWorkspace ?? "Practice workspace"}
            </span>
          </span>
        </Link>

        <nav
          className="flex flex-1 flex-col gap-[18px] overflow-y-auto p-3"
          id="main-navigation"
          aria-label="Main"
        >
          {groups.map((group) => (
            <div key={group.label}>
              <p className="px-2.5 pb-1.5 text-2xs font-bold tracking-[0.1em] text-fg-3 uppercase">
                {group.label}
              </p>
              {group.items.map((item) => (
                <Link
                  key={item.href}
                  className={
                    "flex items-center gap-2.5 rounded-md px-2.5 py-2 text-sm font-medium " +
                    "text-sidebar-fg no-underline transition-colors hover:bg-surface-3 hover:text-fg " +
                    "aria-[current=page]:bg-sidebar-active aria-[current=page]:font-semibold " +
                    "aria-[current=page]:text-sidebar-fg-active"
                  }
                  href={item.href}
                  // aria-current rather than a class alone, so the current
                  // destination is announced and not only coloured.
                  aria-current={pathname === item.href ? "page" : undefined}
                  onClick={() => setMenuOpen(false)}
                >
                  <Icon glyph={item.icon} size="md" tone="opacity-85" />
                  <span>{item.label}</span>
                </Link>
              ))}
            </div>
          ))}
        </nav>

        {/*
          `.sidebar-foot` and `.sidebar-user`. The prototype hides sign-out
          behind a menu on this block; it stays a visible control here, because
          the menu's other items are destinations this build does not have, and
          a menu holding one thing is a click in front of it.
        */}
        <div className="flex flex-col gap-1 border-t border-sidebar-border p-2.5">
          <div className="flex items-center gap-2.5 px-2.5 py-2">
            <span
              className="grid size-8 flex-none place-items-center rounded-full bg-surface-3 text-2xs font-bold text-fg-2"
              aria-hidden="true"
              data-testid="shell-initials"
            >
              {initials(user)}
            </span>
            <span className="min-w-0">
              <span className="block truncate text-sm font-semibold text-fg">
                {displayName(user)}
              </span>
              {/*
                The address beneath the name, because on a shared machine the
                question is which account this is and a name does not answer
                it. Where there is no name the row would say the address twice,
                so it says the workspace instead.
              */}
              <span className="block truncate text-2xs text-fg-3">
                {displayName(user) === user.email
                  ? (activeWorkspace ?? "Candidate")
                  : user.email}
              </span>
            </span>
          </div>
          <Button variant="ghost" size="sm" onClick={() => void signOut()}>
            Sign out
          </Button>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header
          className={
            // A minimum height, and wrapping, rather than a fixed row. At
            // ordinary sizes it is the prototype's one 60px row. At 320px with
            // text at 200% the menu, crumb, switcher and theme toggle do not fit
            // on one line, and the choice is a second row or squeezing the
            // switcher below a usable target; reflow says take the row.
            "sticky top-0 z-50 flex min-h-topbar flex-wrap items-center gap-2.5 " +
            "border-b border-border bg-bg/90 px-4 py-2 backdrop-blur sm:px-6"
          }
        >
          {/*
            Hidden once the sidebar is permanently visible, as the prototype
            hides it above 1024px. A button that opens something already open is
            a control that does nothing, and it would still be in the tab order.
          */}
          <span className="lg:hidden">
            <Button
              variant="ghost"
              size="sm"
              aria-expanded={menuOpen}
              aria-controls="main-navigation"
              onClick={() => setMenuOpen((open) => !open)}
            >
              {menuOpen ? "Close menu" : "Menu"}
            </Button>
          </span>

          {/*
            `.topbar .crumbs`. Derived from the path rather than passed down by
            each page, so a screen cannot disagree with the navigation about
            where it is. A route the sidebar does not offer says nothing, which
            is honest: a crumb there would name a destination that is not in the
            menu it appears to come from.
          */}
          {where === null ? null : (
            <p
              className="flex min-w-0 items-center gap-1.5 text-sm text-fg-3"
              data-testid="shell-location"
            >
              <span className="max-sm:hidden">{where.group}</span>
              <span className="text-fg-muted max-sm:hidden">/</span>
              <span className="truncate font-semibold text-fg">
                {where.item}
              </span>
            </p>
          )}

          {/*
            min-w-0 so this group can give up width. Without it the group was
            as wide as its contents, the switcher's 45vw cap was its floor, and
            the theme toggle beside it pushed the bar past 320px at 200% text.
          */}
          <div className="ml-auto flex min-w-0 items-center gap-1">
            <TenantSwitcher
              memberships={user.memberships}
              activeTenantId={user.activeTenantId}
              onSwitch={onSwitchTenant}
            />
            {/*
              The theme control, which no signed-in screen had. It existed on
              the marketing and sign-in screens only, so somebody who signed in
              could not change the theme again from inside the product.
            */}
            <ThemeToggle />
          </div>
        </header>

        <main
          className="mx-auto w-full max-w-content flex-1 px-4 pt-6 pb-20 sm:px-6 sm:pb-12"
          id="main-content"
        >
          {notice ? <div className="mb-6">{notice}</div> : null}
          {children}
        </main>
      </div>
    </div>
  );
}
