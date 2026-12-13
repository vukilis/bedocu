// Public branding (GET /branding: default colours and the app version for the
// logged-out pages), the personal logo upload types and recent changes.
import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Branding, RecentDocument } from "./types";

/** Image types the server accepts for a logo upload (raster only). */
export const LOGO_ACCEPT = "image/png,image/jpeg,image/webp,image/gif";

export const brandingQueryOptions = queryOptions({
  queryKey: queryKeys.branding,
  queryFn: ({ signal }) => api.get<Branding>("branding", { signal }),
  staleTime: 5 * 60_000,
});

/** Default colours and the app version; works without a session (login, share page). */
export function useBranding() {
  return useQuery(brandingQueryOptions);
}

/** Recently changed notes the user can view (0 = every project). */
export function useRecentDocuments(projectId = 0, opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: queryKeys.recentDocuments(projectId),
    queryFn: ({ signal }) =>
      api
        .get<{ items: RecentDocument[] }>(
          projectId ? `documents/recent?project_id=${projectId}` : "documents/recent",
          { signal },
        )
        .then((r) => r.items),
    staleTime: 30_000,
    enabled: opts?.enabled ?? true,
  });
}
