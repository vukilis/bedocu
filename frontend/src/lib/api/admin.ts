import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  AdminAuthResponse,
  AdminCreateUserRequest,
  AdminDeleteUserResult,
  AdminProject,
  AdminSSOProvider,
  AdminSSOProviderInput,
  AdminSSOProvidersResponse,
  AdminStats,
  AdminUpdateUserRequest,
  AdminUser,
  EffectiveAccess,
  Group,
  GroupMember,
  Page,
  Project,
  ProviderDiscovery,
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

export const adminProjectsQueryOptions = queryOptions({
  queryKey: queryKeys.adminProjects,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: AdminProject[] }>("admin/projects", { signal })).items,
});

export function useAdminProjects() {
  return useQuery(adminProjectsQueryOptions);
}

export const adminStatsQueryOptions = queryOptions({
  queryKey: queryKeys.adminStats,
  queryFn: ({ signal }) => api.get<AdminStats>("admin/stats", { signal }),
});

export function useAdminStats() {
  return useQuery(adminStatsQueryOptions);
}

/** Admin: what a user may do in a project and why (both ids needed). */
export function useEffectiveAccess(userId: number | null, projectId: number | null) {
  return useQuery({
    queryKey: queryKeys.adminAccess(userId ?? 0, projectId ?? 0),
    queryFn: ({ signal }) =>
      api.get<EffectiveAccess>(`admin/access?user_id=${userId}&project_id=${projectId}`, {
        signal,
      }),
    enabled: userId !== null && projectId !== null,
  });
}

/**
 * Admin → Authentication. The server checks SMTP (up to 10 s), so this is
 * fetched once per visit and refreshed only by hand ("Check again").
 */
export const adminAuthQueryOptions = queryOptions({
  queryKey: queryKeys.adminAuth,
  queryFn: ({ signal }) => api.get<AdminAuthResponse>("admin/auth", { signal }),
  staleTime: Number.POSITIVE_INFINITY,
  refetchOnWindowFocus: false,
});

export function useAdminAuth() {
  return useQuery(adminAuthQueryOptions);
}

/** Admin → Authentication → SSO providers. */
export function useAdminSSOProviders() {
  return useQuery({
    queryKey: queryKeys.adminSSOProviders,
    queryFn: ({ signal }) => api.get<AdminSSOProvidersResponse>("admin/auth/providers", { signal }),
  });
}

/**
 * Provider mutations refresh only the provider list and the login methods,
 * not every admin query (Admin → Authentication's SMTP check is slow).
 */
function useSSOProviderMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminSSOProviders }),
        qc.invalidateQueries({ queryKey: queryKeys.authMethods }),
      ]),
  });
}

export function useCreateSSOProvider() {
  return useSSOProviderMutation((body: AdminSSOProviderInput) =>
    api.post<AdminSSOProvider>("admin/auth/providers", body),
  );
}

/** Partial update; an absent or "" client_secret keeps the stored one. */
export function useUpdateSSOProvider() {
  return useSSOProviderMutation(
    ({ id, ...body }: Partial<AdminSSOProviderInput> & { id: number }) =>
      api.patch<AdminSSOProvider>(`admin/auth/providers/${id}`, body),
  );
}

/** Deletes the provider and unlinks every account linked through it. */
export function useDeleteSSOProvider() {
  return useSSOProviderMutation((id: number) => api.delete<void>(`admin/auth/providers/${id}`));
}

/** OpenID Connect discovery of an issuer (oidc template); stores nothing. */
export function useDiscoverSSOProvider() {
  return useMutation({
    mutationFn: (issuer: string) =>
      api.post<ProviderDiscovery>("admin/auth/providers/discover", { issuer }),
  });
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
 * own views that admin actions can change (sidebar projects, /me).
 */
function useAdminMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminAll }),
        qc.invalidateQueries({ queryKey: queryKeys.projects }),
        qc.invalidateQueries({ queryKey: queryKeys.me }),
        qc.invalidateQueries({ queryKey: queryKeys.permissionsAll }),
      ]),
  });
}

// ---------------------------------------------------------------- users

export function useCreateUser() {
  return useAdminMutation((body: AdminCreateUserRequest) =>
    api.post<AdminUser>("admin/users", body),
  );
}

/** Changes a user's email (counts as verified; "" removes it) and display name. */
export function useUpdateUser() {
  return useAdminMutation(({ id, ...body }: AdminUpdateUserRequest & { id: number }) =>
    api.patch<AdminUser>(`admin/users/${id}`, body),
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

/** Sets a temporary password; mustChangePassword asks for a new one at the next request. */
export function useResetUserPassword() {
  return useAdminMutation(
    ({
      id,
      password,
      mustChangePassword,
    }: {
      id: number;
      password: string;
      mustChangePassword?: boolean;
    }) =>
      api.post<void>(`admin/users/${id}/password`, {
        password,
        must_change_password: mustChangePassword ?? false,
      }),
  );
}

/** Turns off a user's two-factor (they lost their device and recovery codes). */
export function useResetUserTotp() {
  return useAdminMutation((id: number) => api.delete<void>(`admin/users/${id}/totp`));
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

/** Access a role ↔ project binding gives: view (titles only) < read (content) < write. */
export type BindingAccess = "view" | "read" | "write";

/** Upserts a role ↔ project binding at the given access level. */
export function useSetBinding() {
  return useAdminMutation(
    ({ roleId, projectId, access }: { roleId: number; projectId: number; access: BindingAccess }) =>
      api.put<Role>(`admin/roles/${roleId}/projects/${projectId}`, {
        can_view: true,
        can_read: access !== "view",
        can_write: access === "write",
      }),
  );
}

export function useDeleteBinding() {
  return useAdminMutation(({ roleId, projectId }: { roleId: number; projectId: number }) =>
    api.delete<Role>(`admin/roles/${roleId}/projects/${projectId}`),
  );
}

// ---------------------------------------------------------------- groups

export const adminGroupsQueryOptions = queryOptions({
  queryKey: queryKeys.adminGroups,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Group[] }>("admin/groups", { signal })).items,
});

/** Admin → Groups: every group, sorted by name. */
export function useAdminGroups() {
  return useQuery(adminGroupsQueryOptions);
}

/** A group's members (admin only). */
export function useGroupMembers(groupId: number) {
  return useQuery({
    queryKey: queryKeys.adminGroupMembers(groupId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: GroupMember[] }>(`admin/groups/${groupId}/members`, { signal }))
        .items,
  });
}

export function useCreateGroup() {
  return useAdminMutation((body: { name: string }) => api.post<Group>("admin/groups", body));
}

export function useRenameGroup() {
  return useAdminMutation(({ id, name }: { id: number; name: string }) =>
    api.patch<Group>(`admin/groups/${id}`, { name }),
  );
}

export function useDeleteGroup() {
  return useAdminMutation((id: number) => api.delete<void>(`admin/groups/${id}`));
}

export function useAddGroupMember() {
  return useAdminMutation(({ groupId, userId }: { groupId: number; userId: number }) =>
    api.put<void>(`admin/groups/${groupId}/members/${userId}`),
  );
}

export function useRemoveGroupMember() {
  return useAdminMutation(({ groupId, userId }: { groupId: number; userId: number }) =>
    api.delete<void>(`admin/groups/${groupId}/members/${userId}`),
  );
}

// ---------------------------------------------------------------- projects

export function useTransferProject() {
  return useAdminMutation(({ id, ownerId }: { id: number; ownerId: number }) =>
    api.put<Project>(`admin/projects/${id}/owner`, { owner_id: ownerId }),
  );
}
