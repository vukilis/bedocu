import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { sessionUser, useStartSession } from "./auth";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  AdminBulkRequest,
  AdminBulkResult,
  AdminDeletePreview,
  AdminUserDetail,
  AdminUserFilter,
  AdminUserPage,
  TotpRequired,
  User,
} from "./types";

// Admin → Users additions (v6.0.0): the filtered list, bulk actions, the
// detail sheet, the delete preview and invites.

/**
 * The query string of GET /admin/users for a filter and page. The "30" and
 * "90" last-login choices become inactive_days (signed in, not since then).
 */
export function userListQuery(filter: AdminUserFilter, cursor: string | null, limit = 100): string {
  const qs = new URLSearchParams({ limit: String(limit) });
  if (cursor) qs.set("cursor", cursor);
  if (filter.q) qs.set("q", filter.q);
  if (filter.status) qs.set("status", filter.status);
  if (filter.role_id) qs.set("role_id", String(filter.role_id));
  if (filter.group_id) qs.set("group_id", String(filter.group_id));
  if (filter.totp) qs.set("totp", filter.totp);
  if (filter.last_login === "never") qs.set("last_login", "never");
  else if (filter.last_login) qs.set("inactive_days", filter.last_login);
  return qs.toString();
}

/** The user list with server-side filters, 100 per page ("Load more"). */
export function useAdminUserList(filter: AdminUserFilter) {
  return useInfiniteQuery({
    queryKey: queryKeys.adminUsersFiltered(filter),
    queryFn: ({ pageParam, signal }) =>
      api.get<AdminUserPage>(`admin/users?${userListQuery(filter, pageParam)}`, { signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
  });
}

/** Refreshes every admin query (users, roles, groups, stats) and /me. */
function useInvalidateAdmin() {
  const qc = useQueryClient();
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: queryKeys.adminAll }),
      qc.invalidateQueries({ queryKey: queryKeys.me }),
      qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
    ]);
}

/** One action for many users; the answer lists each user's outcome. */
export function useBulkUsers() {
  const invalidate = useInvalidateAdmin();
  return useMutation({
    mutationFn: async (body: AdminBulkRequest) =>
      (await api.post<{ items: AdminBulkResult[] }>("admin/users/bulk", body)).items,
    onSettled: invalidate,
  });
}

/** Groups, owned projects, passkeys and linked accounts of a user. */
export function useAdminUserDetail(userId: number, opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: queryKeys.adminUserDetail(userId),
    queryFn: ({ signal }) => api.get<AdminUserDetail>(`admin/users/${userId}/detail`, { signal }),
    enabled: opts?.enabled ?? true,
  });
}

/** Which projects a delete moves to the first admin, with their new names. */
export function useAdminDeletePreview(userId: number, opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: queryKeys.adminUserDeletePreview(userId),
    queryFn: ({ signal }) =>
      api.get<AdminDeletePreview>(`admin/users/${userId}/delete-preview`, { signal }),
    enabled: opts?.enabled ?? true,
    staleTime: 0,
  });
}

/** Mails the user a one-time link to set a password (24 hours). */
export function useInviteUser() {
  const invalidate = useInvalidateAdmin();
  return useMutation({
    mutationFn: (userId: number) => api.post<void>(`admin/users/${userId}/invite`),
    onSuccess: invalidate,
  });
}

/** The invite page: sets the password and signs in (or asks for a TOTP code). */
export function useAcceptInvite() {
  const start = useStartSession();
  return useMutation({
    mutationFn: (body: { token: string; password: string }) =>
      api.post<User | TotpRequired>("auth/invite", body),
    onSuccess: (res) => {
      const user = sessionUser(res);
      if (user) start(user);
    },
  });
}
