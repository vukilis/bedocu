import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  AdminCreateUserRequest,
  AdminDeleteUserResult,
  AdminUser,
  Category,
  Page,
  Role,
  Session,
} from "./types";

// Admin API (/api/v1/admin/...). Every endpoint answers 403 for non-admins.

/** Fetches every page of the user list (ordered by id). */
async function fetchAllUsers(signal?: AbortSignal): Promise<AdminUser[]> {
  const out: AdminUser[] = [];
  let cursor: string | null = null;
  do {
    const qs = new URLSearchParams({ limit: "100" });
    if (cursor) qs.set("cursor", cursor);
    const page: Page<AdminUser> = await api.get<Page<AdminUser>>(`admin/users?${qs}`, { signal });
    out.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return out;
}

export const adminUsersQueryOptions = queryOptions({
  queryKey: queryKeys.adminUsers,
  queryFn: ({ signal }) => fetchAllUsers(signal),
});

export function useAdminUsers(opts?: { enabled?: boolean }) {
  return useQuery({ ...adminUsersQueryOptions, enabled: opts?.enabled ?? true });
}

export const adminRolesQueryOptions = queryOptions({
  queryKey: queryKeys.adminRoles,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Role[] }>("admin/roles", { signal })).items,
});

export function useAdminRoles() {
  return useQuery(adminRolesQueryOptions);
}

export const adminCategoriesQueryOptions = queryOptions({
  queryKey: queryKeys.adminCategories,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Category[] }>("admin/categories", { signal })).items,
});

export function useAdminCategories() {
  return useQuery(adminCategoriesQueryOptions);
}

export function useAdminUserSessions(userId: number, opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: queryKeys.adminUserSessions(userId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Session[] }>(`admin/users/${userId}/sessions`, { signal })).items,
    enabled: opts?.enabled ?? true,
  });
}

/**
 * A mutation that refreshes every admin query afterwards, plus the user's
 * own views that admin actions can change (sidebar categories, /me).
 */
function useAdminMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminAll }),
        qc.invalidateQueries({ queryKey: queryKeys.categories }),
        qc.invalidateQueries({ queryKey: queryKeys.me }),
      ]),
  });
}

// ---------------------------------------------------------------- users

export function useCreateUser() {
  return useAdminMutation((body: AdminCreateUserRequest) =>
    api.post<AdminUser>("admin/users", body),
  );
}

export function useSetUserRoles() {
  return useAdminMutation(({ id, roleIds }: { id: number; roleIds: number[] }) =>
    api.put<AdminUser>(`admin/users/${id}/roles`, { role_ids: roleIds }),
  );
}

export function useSetUserDisabled() {
  return useAdminMutation(({ id, disabled }: { id: number; disabled: boolean }) =>
    api.post<AdminUser>(`admin/users/${id}/${disabled ? "disable" : "enable"}`),
  );
}

export function useResetUserPassword() {
  return useAdminMutation(({ id, password }: { id: number; password: string }) =>
    api.post<void>(`admin/users/${id}/password`, { password }),
  );
}

export function useDeleteUser() {
  return useAdminMutation((id: number) => api.delete<AdminDeleteUserResult>(`admin/users/${id}`));
}

export function useRevokeUserSession() {
  return useAdminMutation(({ userId, sessionId }: { userId: number; sessionId: number }) =>
    api.delete<void>(`admin/users/${userId}/sessions/${sessionId}`),
  );
}

export function useRevokeUserSessions() {
  return useAdminMutation((userId: number) =>
    api.delete<{ revoked: number }>(`admin/users/${userId}/sessions`),
  );
}

// ---------------------------------------------------------------- roles

export function useCreateRole() {
  return useAdminMutation((body: { name: string; description: string }) =>
    api.post<Role>("admin/roles", body),
  );
}

export function useUpdateRole() {
  return useAdminMutation(({ id, ...body }: { id: number; name: string; description: string }) =>
    api.patch<Role>(`admin/roles/${id}`, body),
  );
}

export function useDeleteRole() {
  return useAdminMutation((id: number) => api.delete<void>(`admin/roles/${id}`));
}

/** Access a role ↔ category binding gives: view (titles only) < read (content) < write. */
export type BindingAccess = "view" | "read" | "write";

/** Upserts a role ↔ category binding at the given access level. */
export function useSetBinding() {
  return useAdminMutation(
    ({
      roleId,
      categoryId,
      access,
    }: {
      roleId: number;
      categoryId: number;
      access: BindingAccess;
    }) =>
      api.put<Role>(`admin/roles/${roleId}/categories/${categoryId}`, {
        can_view: true,
        can_read: access !== "view",
        can_write: access === "write",
      }),
  );
}

export function useDeleteBinding() {
  return useAdminMutation(({ roleId, categoryId }: { roleId: number; categoryId: number }) =>
    api.delete<Role>(`admin/roles/${roleId}/categories/${categoryId}`),
  );
}

// ---------------------------------------------------------------- categories

export function useTransferCategory() {
  return useAdminMutation(({ id, ownerId }: { id: number; ownerId: number }) =>
    api.put<Category>(`admin/categories/${id}/owner`, { owner_id: ownerId }),
  );
}
