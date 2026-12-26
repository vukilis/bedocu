import { useMutation, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { OAuthDecision, OAuthRequest } from "./types";

// The OAuth consent page (v9.0.0). Managing apps and grants: oauth-apps.ts.

/** GET /oauth/authorize: checks the app's request and says what to show. */
export function useOAuthRequest(query: string) {
  return useQuery({
    queryKey: queryKeys.oauthRequest(query),
    queryFn: ({ signal }) => api.get<OAuthRequest>(`oauth/authorize?${query}`, { signal }),
    retry: false,
    // Always the current consent, but no change under the user's hands.
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
}

/** POST /oauth/authorize: the answer; it says where to go next. */
export function useDecideOAuth(query: string) {
  return useMutation({
    mutationFn: (decision: OAuthDecision["decision"]) =>
      api.post<{ redirect_to: string }>("oauth/authorize", {
        query,
        decision,
      } satisfies OAuthDecision),
  });
}
