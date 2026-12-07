import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Page, SearchHit } from "./types";

/** Results per search request (the server caps it at search.max_results). */
export const SEARCH_LIMIT = 20;

/**
 * Full-text search over the readable notes (GET /search). `q` should already
 * be debounced; an empty query does not hit the server. categoryId 0 = all.
 * The previous results stay on screen while the next query loads.
 */
export function useSearch(q: string, categoryId = 0) {
  const query = q.trim();
  return useQuery({
    queryKey: queryKeys.search(query, categoryId),
    queryFn: ({ signal }) => {
      const qs = new URLSearchParams({ q: query, limit: String(SEARCH_LIMIT) });
      if (categoryId > 0) qs.set("category", String(categoryId));
      return api.get<Page<SearchHit>>(`search?${qs}`, { signal });
    },
    enabled: query !== "",
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  });
}
