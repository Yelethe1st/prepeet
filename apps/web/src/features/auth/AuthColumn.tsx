import Link from "next/link";
import type { ReactNode } from "react";

import { Wordmark } from "@/shared/components";

/**
 * The single-column authentication layout, ported from `.auth-full`.
 *
 * The prototype uses two layouts, not one. `login.html` and `register.html`
 * are `.auth`, the two-panel arrangement with the candidate's words beside the
 * form, and every other authentication screen is `.auth-full`: brand at the
 * top, one centred card, a centred footer. The port used the two-panel layout
 * everywhere, which put a testimonial about failing nineteen interviews beside
 * a box for typing six digits, and left the card stranded in the middle of a
 * half-width column.
 *
 * The split is not arbitrary. Login and register are where somebody decides
 * whether to use the product, and the panel is the argument for it. Every
 * screen here belongs to somebody who has already decided and is partway
 * through something; the argument is spent, and the screen should be the task.
 *
 * The values are the prototype's: 24px of padding, a 480px card rather than
 * the 420px the two-panel screens use, and the card centred in what is left.
 */
export function AuthColumn({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-screen flex-col bg-bg p-6">
      <a className="skip-link" href="#main-content">
        Skip to main content
      </a>

      {/*
        No theme toggle, though the prototype's `.auth-top` carries one. The
        two-panel layout has never had one either, and a toggle that appears on
        this screen and not on sign-in reads as a bug rather than as a feature.
        It belongs on both or neither, which is a decision about the shell.
      */}
      <div className="flex items-center justify-between gap-3">
        <Link
          href="/"
          aria-label="Prepeet home"
          className="flex items-center gap-2.5 text-[18px] font-bold tracking-[-0.02em] text-fg no-underline"
        >
          <Wordmark />
          Prepeet
        </Link>
      </div>

      <main className="flex flex-1 flex-col justify-center" id="main-content">
        {children}
      </main>

      <footer className="flex flex-wrap justify-center gap-x-[14px] gap-y-2 text-xs text-fg-3">
        <span>© 2026 Prepeet</span>
        <Link className="text-fg-3 hover:text-fg" href="/">
          About Prepeet
        </Link>
        <Link className="text-fg-3 hover:text-fg" href="/login">
          Sign in
        </Link>
      </footer>
    </div>
  );
}
