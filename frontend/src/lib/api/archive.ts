import {
  infiniteQueryOptions,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { ArchivedDocument, Document, Page } from "./types";

/** The query string of a list page: ?category_id=&cursor=&limit= (exported for tests). */
export function listQuery(categoryId: number, cursor: string | null, limit = 50): string {
  const qs = new URLSearchParams({ limit: String(limit) });
  if (categoryId > 0) qs.set("category_id", String(categoryId));
  if (cursor) qs.set("cursor", cursor);
  return qs.toString();
}

export function archiveQueryOptions(categoryId: number) {
  return infiniteQueryOptions({
    queryKey: queryKeys.archive(categoryId),
    queryFn: ({ pageParam, signal }) =>
      api.get<Page<ArchivedDocument>>(`archive?${listQuery(categoryId, pageParam)}`, { signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
    // Changed from many places (editor, other users): refetch whenever the page opens.
    staleTime: 0,
  });
}

/** Archived documents in the readable categories, newest archived first (0 = all categories). */
export function useArchive(categoryId: number) {
  return useInfiniteQuery(archiveQueryOptions(categoryId));
}

/** Moves an archived document back to its category and folder; answers with the document. */
export function useRestoreDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.post<Document>(`archive/${id}/restore`),
    onSuccess: (doc) => {
      qc.setQueryData(queryKeys.document(doc.id), doc);
      void qc.invalidateQueries({ queryKey: queryKeys.archiveAll });
      void qc.invalidateQueries({ queryKey: queryKeys.categoryDocuments(doc.category_id) });
      void qc.invalidateQueries({ queryKey: queryKeys.categories }); // document_count
      void qc.invalidateQueries({ queryKey: queryKeys.attachmentsAll }); // "archived" flag
    },
  });
}

/** Deletes an archived document for good (file, row and version history). */
export function usePurgeDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`archive/${id}`),
    onSuccess: (_data, id) => {
      qc.removeQueries({ queryKey: queryKeys.document(id) });
      void qc.invalidateQueries({ queryKey: queryKeys.archiveAll });
      void qc.invalidateQueries({ queryKey: queryKeys.attachmentsAll }); // document link is gone
    },
  });
}
