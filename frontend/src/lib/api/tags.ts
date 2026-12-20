// Tags (v7.0.0): "#tag" written in notes, listed per readable note.
import {
  infiniteQueryOptions,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { DocType, TagCount, TagDocumentsPage, TagRewriteResult } from "./types";

/** Notes per page in a tag's list. */
export const TAG_DOCUMENTS_LIMIT = 50;

export function fetchTags(
  opts: { projectId?: number; type?: DocType | null; q?: string; limit?: number },
  signal?: AbortSignal,
): Promise<TagCount[]> {
  const qs = new URLSearchParams();
  if (opts.projectId) qs.set("project_id", String(opts.projectId));
  if (opts.type) qs.set("type", opts.type);
  if (opts.q) qs.set("q", opts.q);
  if (opts.limit) qs.set("limit", String(opts.limit));
  const s = qs.toString();
  return api
    .get<{ items: TagCount[] | null }>(`tags${s ? `?${s}` : ""}`, { signal })
    .then((r) => r.items ?? []);
}

export function tagsQueryOptions(type: DocType | null = null, projectId = 0) {
  return queryOptions({
    queryKey: queryKeys.tags(projectId, type ?? ""),
    queryFn: ({ signal }) => fetchTags({ type, projectId }, signal),
    staleTime: 30_000,
  });
}

/**
 * Every tag of the readable notes (sorted by tag), optionally of one note
 * type and one project (0 = all).
 */
export function useTags(
  type: DocType | null = null,
  opts?: { enabled?: boolean; projectId?: number },
) {
  return useQuery({
    ...tagsQueryOptions(type, opts?.projectId ?? 0),
    enabled: opts?.enabled ?? true,
  });
}

export function tagDocumentsQueryOptions(tag: string, type: DocType | null, projectId = 0) {
  return infiniteQueryOptions({
    queryKey: queryKeys.tagDocuments(tag, type ?? "", projectId),
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams({ tag, limit: String(TAG_DOCUMENTS_LIMIT) });
      if (type) qs.set("type", type);
      if (projectId) qs.set("project_id", String(projectId));
      if (pageParam) qs.set("cursor", pageParam);
      return api.get<TagDocumentsPage>(`tags/documents?${qs}`, { signal });
    },
    initialPageParam: "",
    // "" or null = the last page.
    getNextPageParam: (last) => last.next_cursor || undefined,
    staleTime: 30_000,
  });
}

/** The notes with exactly this tag, by title; "Load more" via fetchNextPage. */
export function useTagDocuments(
  tag: string,
  type: DocType | null,
  opts?: { enabled?: boolean; projectId?: number },
) {
  return useInfiniteQuery({
    ...tagDocumentsQueryOptions(tag, type, opts?.projectId ?? 0),
    enabled: (opts?.enabled ?? true) && tag !== "",
  });
}

/**
 * Rewrites a tag in the notes the user can write: rename/merge ("to" set) or
 * remove (the '#' dropped, the word stays). Each note is saved like an edit,
 * so tags, note contents and search results are refetched.
 */
export function useRewriteTag() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: { from: string; to?: string }) =>
      req.to
        ? api.post<TagRewriteResult>("tags/rename", { from: req.from, to: req.to })
        : api.post<TagRewriteResult>("tags/remove", { tag: req.from }),
    onSuccess: (r) => {
      if (r.changed === 0) return qc.invalidateQueries({ queryKey: queryKeys.tagsAll });
      return Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.tagsAll }),
        qc.invalidateQueries({ queryKey: queryKeys.documentsAll }),
      ]);
    },
  });
}
