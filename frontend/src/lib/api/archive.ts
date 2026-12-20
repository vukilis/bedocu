import {
  infiniteQueryOptions,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { ArchivedDocument, Document, Page } from "./types";

/** The query string of a list page: ?project_id=&cursor=&limit= (exported for tests). */
export function listQuery(projectId: number, cursor: string | null, limit = 50): string {
  const qs = new URLSearchParams({ limit: String(limit) });
  if (projectId > 0) qs.set("project_id", String(projectId));
  if (cursor) qs.set("cursor", cursor);
  return qs.toString();
}

export function archiveQueryOptions(projectId: number) {
  return infiniteQueryOptions({
    queryKey: queryKeys.archive(projectId),
    queryFn: ({ pageParam, signal }) =>
      api.get<Page<ArchivedDocument>>(`archive?${listQuery(projectId, pageParam)}`, { signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
    // Changed from many places (editor, other users): refetch whenever the page opens.
    staleTime: 0,
  });
}

/** Archived documents in the readable projects, newest archived first (0 = all projects). */
export function useArchive(projectId: number) {
  return useInfiniteQuery(archiveQueryOptions(projectId));
}

/** Moves an archived document back to its project and folder; answers with the document. */
export function useRestoreDocument() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.post<Document>(`archive/${id}/restore`),
    onSuccess: (doc) => {
      qc.setQueryData(queryKeys.document(doc.id), doc);
      void qc.invalidateQueries({ queryKey: queryKeys.archiveAll });
      void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(doc.project_id) });
      void qc.invalidateQueries({ queryKey: queryKeys.projects }); // document_count
      void qc.invalidateQueries({ queryKey: queryKeys.attachmentsAll }); // "archived" flag
      void qc.invalidateQueries({ queryKey: queryKeys.tagsAll }); // its tags count again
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
