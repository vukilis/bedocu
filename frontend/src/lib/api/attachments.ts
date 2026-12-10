import {
  infiniteQueryOptions,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { listQuery } from "./archive";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Attachment, AttachmentListItem, Page } from "./types";

/** Uploads one file into a project's _attachments/ (from the editor; linked to the document once it exists). */
export function uploadAttachment(
  projectId: number,
  file: File,
  documentId?: number,
): Promise<Attachment> {
  const form = new FormData();
  form.append("file", file, file.name);
  const qs = documentId ? `?document_id=${documentId}` : "";
  return api.post<Attachment>(`projects/${projectId}/attachments${qs}`, form);
}

export function attachmentsQueryOptions(projectId: number) {
  return infiniteQueryOptions({
    queryKey: queryKeys.attachments(projectId),
    queryFn: ({ pageParam, signal }) =>
      api.get<Page<AttachmentListItem>>(`attachments?${listQuery(projectId, pageParam)}`, {
        signal,
      }),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
    // Changed from many places (editor, other users): refetch whenever the page opens.
    staleTime: 0,
  });
}

/** Attachments in the readable projects, newest first (0 = all projects). */
export function useAttachments(projectId: number) {
  return useInfiniteQuery(attachmentsQueryOptions(projectId));
}

/** Deletes an attachment's file and row. Links to it in documents break. */
export function useDeleteAttachment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`attachments/${id}`),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.attachmentsAll }),
  });
}
