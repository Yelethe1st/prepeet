import { useQuery } from "@tanstack/react-query";

import { listOAuthProviders } from "@/lib/auth/api";

/**
 * Which sign-in providers this deployment offers.
 *
 * A hook rather than the query written twice, because two callers now depend
 * on the answer and they must agree: the buttons on the sign-in screen, and
 * the recovery screen's advice to use single sign-on instead. Two queries with
 * different keys would be two requests and, worse, two answers in flight, so a
 * deployment with no providers could still be told to go and use one.
 */
export function useOAuthProviders() {
  return useQuery({
    queryKey: ["oauth-providers"],
    queryFn: listOAuthProviders,
    // The set changes when a deployment changes, not while somebody is
    // looking at the page.
    staleTime: 5 * 60 * 1000,
  });
}
