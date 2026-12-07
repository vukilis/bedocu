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

/** Uploads one file into a category's _attachments/ (optionally linked to a document). */
export function uploadAttachment(
  categoryId: number,
  file: File,
  documentId?: number,
): Promise<Attachment> {
  const form = new FormData();
  form.append("file", file, file.name);
  const qs = documentId ? `?document_id=${documentId}` : "";
  return api.post<Attachment>(`categories/${categoryId}/attachments${qs}`, form);
}

export function attachmentsQueryOptions(categoryId: number) {
  return infiniteQueryOptions({
    queryKey: queryKeys.attachments(categoryId),
    queryFn: ({ pageParam, signal }) =>
      api.get<Page<AttachmentListItem>>(`attachments?${listQuery(categoryId, pageParam)}`, {
        signal,
      }),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
    // Changed from many places (editor, other users): refetch whenever the page opens.
    staleTime: 0,
  });
}

/** Attachments in the readable categories, newest first (0 = all categories). */
export function useAttachments(categoryId: number) {
  return useInfiniteQuery(attachmentsQueryOptions(categoryId));
}

/** Uploads a file from the Attachments page (no document link). */
export function useUploadAttachment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ categoryId, file }: { categoryId: number; file: File }) =>
      uploadAttachment(categoryId, file),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.attachmentsAll }),
  });
}

/** Deletes an attachment's file and row. Links to it in documents break. */
export function useDeleteAttachment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`attachments/${id}`),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.attachmentsAll }),
  });
}
