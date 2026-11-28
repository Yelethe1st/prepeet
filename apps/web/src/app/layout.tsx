import type { Metadata } from "next";
import { Figtree, Fraunces, JetBrains_Mono } from "next/font/google";
import { cookies } from "next/headers";
import type { ReactNode } from "react";

import "@/shared/styles/theme.css";

import { COOKIE_NAME, themeFromCookie } from "@/shared/themePreference";
import { ClientTracing } from "@/lib/api/ClientTracing";
import { QueryProvider } from "@/lib/api/QueryProvider";

/*
 * The three faces the design system names.
 *
 * tokens.css has asked for Figtree, Fraunces and JetBrains Mono since WEB-01
 * and nothing ever fetched them, so every screen rendered in the fallbacks:
 * system-ui for the body and Georgia for the display face. A token that names a
 * font nobody loaded is a token that is not telling the truth, and the display
 * face is most of the difference between the prototype's front page and a page
 * that merely has the same words on it.
 *
 * Served by the application rather than by Google: next/font downloads the
 * files at build time and serves them from this origin, so there is no request
 * to a third party from a visitor's browser and nothing to consent to.
 *
 * No `weight`. All three are variable fonts, so one file covers every weight the
 * design system uses, and listing weights would download a static instance per
 * weight instead.
 *
 * `display: "swap"` so text is readable in the fallback while the face loads.
 * The alternative is invisible text on a slow connection, which is worse than
 * text in the wrong font.
 */
const sans = Figtree({
  subsets: ["latin"],
  variable: "--font-figtree",
  display: "swap",
});
const display = Fraunces({
  subsets: ["latin"],
  variable: "--font-fraunces",
  display: "swap",
});
const mono = JetBrains_Mono({
  subsets: ["latin"],
  variable: "--font-jetbrains",
  display: "swap",
});

export const metadata: Metadata = {
  title: "Prepeet",
  description:
    "Voice-first interview practice and structured employer screening.",
};

/**
 * The document shell.
 *
 * `lang` is set explicitly because assistive technology chooses a voice from it,
 * and the product is en-GB first.
 *
 * The theme comes from a cookie so the server sends the selected palette in
 * the initial markup. That avoids both a flash of the default theme and an
 * inline script in React's client-rendered tree.
 */
export default async function RootLayout({
  children,
}: {
  children: ReactNode;
}) {
  const cookieStore = await cookies();
  const theme = themeFromCookie(cookieStore.get(COOKIE_NAME)?.value);

  return (
    <html
      lang="en-GB"
      data-theme={theme}
      // The three font variables land on the document element, which is where
      // tokens.css reads them from.
      className={`${sans.variable} ${display.variable} ${mono.variable}`}
    >
      {/*
        Browser extensions write to the body element before React hydrates.
        ColorZilla stamps cz-shortcut-listen, password managers and grammar
        tools add their own, and React reports each one as a hydration
        mismatch because the server rendered nothing of the kind. The warning
        is about the visitor's browser rather than about this application, and
        it is noise the next real mismatch would be lost in.

        suppressHydrationWarning does not inherit, which is why it is here as
        well as on the html element. It covers this element's own attributes
        and text and nothing below it, so the tree inside is still checked
        normally. What it costs is a genuine mismatch in body's own attributes
        going unreported, and body carries none: no className, no data
        attributes, nothing derived from a date or a random value.
      */}
      <body suppressHydrationWarning>
        {/*
          At the root so every route shares one cache. Two providers would mean
          two caches and the same request made twice, which is the problem the
          library is there to solve.
        */}
        <ClientTracing />
        <QueryProvider>{children}</QueryProvider>
      </body>
    </html>
  );
}
