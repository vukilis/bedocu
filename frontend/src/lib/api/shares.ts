import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { AdminShare, Page, PublicDocument, Share, ShareExpiryDays } from "./types";

// Public read-only links. Managing a note's links needs write access to its
// category; the server answers 404 for everything when public sharing is off.

/** Live public links of a note (at most one today). */
export function useDocumentShares(docId: number, opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: queryKeys.shares(docId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Share[] }>(`documents/${docId}/shares`, { signal })).items,
    enabled: opts?.enabled ?? true,
  });
}

export function useCreateShare(docId: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (expiresInDays: ShareExpiryDays) =>
      api.post<Share>(`documents/${docId}/shares`, { expires_in_days: expiresInDays }),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.shares(docId) });
      void qc.invalidateQueries({ queryKey: queryKeys.adminShares });
    },
  });
}

export function useRevokeShare(docId: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (shareId: number) => api.delete<void>(`documents/${docId}/shares/${shareId}`),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.shares(docId) });
      void qc.invalidateQueries({ queryKey: queryKeys.adminShares });
    },
  });
}

async function fetchAllShares(signal?: AbortSignal): Promise<AdminShare[]> {
  const out: AdminShare[] = [];
  let cursor: string | null = null;
  do {
    const qs = new URLSearchParams({ limit: "100" });
    if (cursor) qs.set("cursor", cursor);
    const page: Page<AdminShare> = await api.get<Page<AdminShare>>(`admin/shares?${qs}`, {
      signal,
    });
    out.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return out;
}

/** Admin: every live public link, newest first. */
export function useAdminShares(opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: queryKeys.adminShares,
    queryFn: ({ signal }) => fetchAllShares(signal),
    enabled: opts?.enabled ?? true,
  });
}

export function useAdminRevokeShare() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (share: AdminShare) => api.delete<void>(`admin/shares/${share.id}`),
    onSettled: (_data, _err, share) => {
      void qc.invalidateQueries({ queryKey: queryKeys.adminShares });
      void qc.invalidateQueries({ queryKey: queryKeys.shares(share.document_id) });
    },
  });
}

/** The public page's document (no session needed). */
export function publicShareQueryOptions(token: string) {
  return queryOptions({
    queryKey: queryKeys.publicShare(token),
    queryFn: ({ signal }) =>
      api.get<PublicDocument>(`public/shares/${encodeURIComponent(token)}`, { signal }),
    retry: false,
  });
}

/** URL prefix of a shared note's attachments (only the ones it links to are served). */
export function publicAttachmentBase(token: string): string {
  return `/api/v1/public/shares/${encodeURIComponent(token)}/attachments/`;
}
