import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Document, Page, Version, VersionSummary } from "./types";

const PAGE_SIZE = 50;

/** A document's version history, newest first, one page at a time. */
export function useVersions(docId: number, opts?: { enabled?: boolean }) {
  return useInfiniteQuery({
    queryKey: queryKeys.versions(docId),
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams({ limit: String(PAGE_SIZE) });
      if (pageParam) qs.set("cursor", pageParam);
      return api.get<Page<VersionSummary>>(`documents/${docId}/versions?${qs}`, { signal });
    },
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    enabled: opts?.enabled ?? true,
  });
}

/** One version with its content (immutable, so it never goes stale). */
export function useVersion(docId: number, versionId: number | null) {
  return useQuery({
    queryKey: queryKeys.version(docId, versionId ?? 0),
    queryFn: ({ signal }) =>
      api.get<Version>(`documents/${docId}/versions/${versionId}`, { signal }),
    enabled: versionId !== null,
    staleTime: Number.POSITIVE_INFINITY,
  });
}

/** Restores a version (If-Match: the document version the editor is based on). */
export function useRestoreVersion() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { docId: number; versionId: number; baseVersion: number }) =>
      api.post<Document>(`documents/${v.docId}/versions/${v.versionId}/restore`, undefined, {
        headers: { "If-Match": String(v.baseVersion) },
      }),
    onSuccess: (doc) => {
      qc.setQueryData(queryKeys.document(doc.id), doc);
      void qc.invalidateQueries({ queryKey: queryKeys.versions(doc.id) });
      void qc.invalidateQueries({ queryKey: queryKeys.categoryDocuments(doc.category_id) });
    },
  });
}
