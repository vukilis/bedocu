// Links between notes, @mentions and notifications.

import type { InfiniteData } from "@tanstack/react-query";
import {
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useLiveConnected } from "../live";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  Backlink,
  NotificationCounts,
  NotificationPage,
  ProjectMember,
  SubscriptionResponse,
} from "./types";

/** How often the bell's counts are refreshed (also on window focus). */
const UNREAD_POLL_MS = 15_000;
const PAGE_SIZE = 30;

/** Notes that link to docId, in projects I can read (read access needed). */
export function useBacklinks(docId: number, { enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({
    enabled,
    queryKey: queryKeys.backlinks(docId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Backlink[] }>(`documents/${docId}/backlinks`, { signal })).items,
  });
}

export function projectMembersQueryOptions(projectId: number) {
  return queryOptions({
    queryKey: queryKeys.projectMembers(projectId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: ProjectMember[] }>(`projects/${projectId}/members`, { signal }))
        .items,
    staleTime: 5 * 60_000,
  });
}

/** Users who can read the project: who a note there can @mention (read access needed). */
export function useProjectMembers(projectId: number | null, enabled = true) {
  return useQuery({
    ...projectMembersQueryOptions(projectId ?? 0),
    enabled: enabled && projectId !== null && projectId > 0,
  });
}

/**
 * The bell's counts (unread, unseen): polled while the event stream is down,
 * else refreshed by notification events (and on window focus either way).
 */
export function useUnreadNotifications() {
  const live = useLiveConnected();
  return useQuery({
    queryKey: queryKeys.notificationsUnread,
    queryFn: ({ signal }) => api.get<NotificationCounts>("me/notifications/unread", { signal }),
    refetchInterval: live ? false : UNREAD_POLL_MS,
    refetchOnWindowFocus: true,
  });
}

/** My notifications, newest first (loaded while the bell's popover is open). */
export function useNotifications(enabled: boolean) {
  return useInfiniteQuery({
    queryKey: queryKeys.notifications,
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams({ limit: String(PAGE_SIZE) });
      if (pageParam) qs.set("cursor", pageParam);
      return api.get<NotificationPage>(`me/notifications?${qs}`, { signal });
    },
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    enabled,
  });
}

/** Opening the panel: everything there is seen, so the bell's badge clears at once. */
export function useMarkNotificationsSeen() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.post<void>("me/notifications/seen"),
    onMutate: () => {
      qc.setQueryData<NotificationCounts>(queryKeys.notificationsUnread, (c) =>
        c ? { ...c, unseen: 0 } : c,
      );
    },
    onSettled: () => qc.invalidateQueries({ queryKey: queryKeys.notificationsUnread }),
  });
}

/** Dismisses one notification: it leaves the panel right away. */
export function useDeleteNotification() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`me/notifications/${id}`),
    onMutate: (id) => {
      qc.setQueryData<InfiniteData<NotificationPage>>(queryKeys.notifications, (d) =>
        d
          ? {
              ...d,
              pages: d.pages.map((p) => ({ ...p, items: p.items.filter((n) => n.id !== id) })),
            }
          : d,
      );
    },
    onSettled: () => qc.invalidateQueries({ queryKey: queryKeys.notificationsAll }),
  });
}

/** Marks one notification ({id}), a note's ({document_id}) or all ({}) read. */
export function useMarkNotificationsRead() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { id?: number; document_id?: number }) =>
      api.post<void>("me/notifications/read", body),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.notificationsAll }),
  });
}

/** Whether I follow docId (read access needed). */
export function useSubscription(docId: number) {
  return useQuery({
    queryKey: queryKeys.subscription(docId),
    queryFn: ({ signal }) =>
      api.get<SubscriptionResponse>(`documents/${docId}/subscription`, { signal }),
  });
}

/** Follow (true) or stop following (false) docId: changes by others notify me. */
export function useSetSubscription(docId: number) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (on: boolean) =>
      on
        ? api.put<SubscriptionResponse>(`documents/${docId}/subscription`)
        : api.delete<SubscriptionResponse>(`documents/${docId}/subscription`),
    onSuccess: (data) => qc.setQueryData(queryKeys.subscription(docId), data),
  });
}
