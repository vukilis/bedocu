import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { DocType, Page, SearchHit } from "./types";

/** Results per search request (the server caps it at search.max_results). */
export const SEARCH_LIMIT = 20;

/**
 * Full-text search over the readable notes (GET /search). `q` should already
 * be debounced; an empty query does not hit the server. projectId 0 = all,
 * type undefined = every note type, tag "" = any (else notes with that tag or one under it).
 * The previous results stay on screen while the next query loads.
 */
export function useSearch(q: string, projectId = 0, type?: DocType, tag = "") {
  const query = q.trim();
  return useQuery({
    queryKey: queryKeys.search(query, projectId, type ?? "", tag),
    queryFn: ({ signal }) => {
      const qs = new URLSearchParams({ q: query, limit: String(SEARCH_LIMIT) });
      if (projectId > 0) qs.set("project", String(projectId));
      if (type) qs.set("type", type);
      if (tag) qs.set("tag", tag);
      return api.get<Page<SearchHit>>(`search?${qs}`, { signal });
    },
    enabled: query !== "",
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  });
}
