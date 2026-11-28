import { useQuery } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import type { OAuthProviders } from "@/lib/auth/api";
import { listOAuthProviders } from "@/lib/auth/api";

/**
 * Which sign-in providers this deployment offers.
 *
 * A hook rather than the query written twice, because two callers depend on
 * the answer and they must agree: the buttons on the sign-in screen, and the
 * recovery screen's advice to use single sign-on instead. Two queries with
 * different keys would be two requests and, worse, two answers in flight, so a
 * deployment with no providers could still be told to go and use one.
 *
 * # Why it is remembered across visits
 *
 * The buttons are the first thing on the sign-in screen and they were the last
 * thing to arrive: the list came from a request that could not start until the
 * page had hydrated, so every visit showed placeholders and then buttons. The
 * answer is the same for everybody and changes when a deployment changes, so
 * the only reason to fetch it before showing anything was that nothing had
 * kept it.
 *
 * Now the last answer is kept, and a visit that has one renders the buttons in
 * its first paint with no request at all. The request still happens, in the
 * background, and corrects what was drawn: `initialDataUpdatedAt` carries the
 * age of the remembered answer, so react-query treats one older than the stale
 * time as stale and refetches immediately rather than trusting it for another
 * five minutes.
 *
 * The failure this can produce is bounded and is the one already accepted
 * elsewhere: a provider removed from a deployment stays on the screen for one
 * paint before the refetch drops it. Pressing it in that moment fails at the
 * provider, which is what pressing it did before this existed.
 */

const KEY = "prepeet.oauth-providers";

interface Remembered {
  answer: OAuthProviders;
  at: number;
}

/**
 * localStorage rather than session storage, because the point is the visit
 * after this one, and a tab-scoped memory forgets exactly when it would help.
 *
 * Nothing here is about the person. It is the deployment's own list, which is
 * why it may be written to a disk that other people can read.
 */
function remembered(): Remembered | null {
  try {
    const raw = localStorage.getItem(KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<Remembered>;
    if (!parsed.answer || !Array.isArray(parsed.answer.providers)) return null;
    if (typeof parsed.at !== "number") return null;
    return { answer: parsed.answer, at: parsed.at };
  } catch {
    // Private windows and blocked site data genuinely throw. The screen then
    // behaves exactly as it did before any of this: it waits once.
    return null;
  }
}

function remember(answer: OAuthProviders): void {
  try {
    localStorage.setItem(KEY, JSON.stringify({ answer, at: Date.now() }));
  } catch {
    // A visit that cannot remember is a visit that waits. Nothing else breaks.
  }
}

/** How long an answer is trusted without asking again. */
const STALE_AFTER = 5 * 60 * 1000;

// React uses the server snapshot for the browser's hydration render, then
// switches to the client snapshot. That makes browser-only storage available
// immediately after hydration without making the first client tree differ
// from the HTML the server sent.
const subscribeToHydration = () => () => {};
const clientSnapshot = () => true;
const serverSnapshot = () => false;

export function useOAuthProviders() {
  const hydrated = useSyncExternalStore(
    subscribeToHydration,
    clientSnapshot,
    serverSnapshot,
  );
  const cached = hydrated ? remembered() : null;

  return useQuery({
    queryKey: ["oauth-providers"],
    queryFn: async () => {
      const answer = await listOAuthProviders();
      remember(answer);
      return answer;
    },
    // The set changes when a deployment changes, not while somebody is
    // looking at the page.
    staleTime: STALE_AFTER,
    ...(cached
      ? {
          initialData: cached.answer,
          initialDataUpdatedAt: cached.at,
          // If hydration already created the query in its pending state,
          // initialData no longer initializes it. Placeholder data covers that
          // one transition while the request already in flight completes.
          placeholderData: cached.answer,
        }
      : {}),
  });
}
