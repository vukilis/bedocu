import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  OAuthApp,
  OAuthAppListItem,
  OAuthAppUser,
  OAuthAppWithSecret,
  OAuthGrant,
} from "./types";

// OAuth applications (v9.0.0): the registry (Admin → Applications) and what
// users allowed (Settings → Authorized apps, Admin → Users → details).

function useOAuthMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminOAuthApps }),
        qc.invalidateQueries({ queryKey: queryKeys.myOAuthGrants }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** GET /admin/oauth-apps. */
export function useOAuthApps() {
  return useQuery({
    queryKey: queryKeys.adminOAuthApps,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: OAuthAppListItem[] }>("admin/oauth-apps", { signal })).items,
  });
}

/** Registers an app; the answer holds its client secret. */
export function useCreateOAuthApp() {
  return useOAuthMutation((req: { name: string; redirect_uris: string[] }) =>
    api.post<OAuthAppWithSecret>("admin/oauth-apps", req),
  );
}

export function useUpdateOAuthApp() {
  return useOAuthMutation(
    ({ id, ...req }: { id: number; name?: string; redirect_uris?: string[]; enabled?: boolean }) =>
      api.patch<OAuthApp>(`admin/oauth-apps/${id}`, req),
  );
}

export function useDeleteOAuthApp() {
  return useOAuthMutation((id: number) => api.delete<void>(`admin/oauth-apps/${id}`));
}

/** A new client secret; the old one stops working. */
export function useRotateOAuthAppSecret() {
  return useOAuthMutation((id: number) =>
    api.post<OAuthAppWithSecret>(`admin/oauth-apps/${id}/rotate-secret`),
  );
}

/** Uploads a logo, or removes it with null. */
export function useSetOAuthAppLogo() {
  return useOAuthMutation(async ({ id, file }: { id: number; file: File | null }) => {
    if (!file) return api.delete<void>(`admin/oauth-apps/${id}/logo`);
    const form = new FormData();
    form.append("file", file);
    await api.post<OAuthApp>(`admin/oauth-apps/${id}/logo`, form);
  });
}

/** GET /admin/oauth-apps/{id}/grants: the users who authorized the app. */
export function useOAuthAppUsers(id: number) {
  return useQuery({
    queryKey: queryKeys.adminOAuthAppUsers(id),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: OAuthAppUser[] }>(`admin/oauth-apps/${id}/grants`, { signal })).items,
  });
}

/** GET /admin/users/{id}/oauth-grants. */
export function useAdminUserOAuthGrants(userId: number) {
  return useQuery({
    queryKey: queryKeys.adminUserOAuthGrants(userId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: OAuthGrant[] }>(`admin/users/${userId}/oauth-grants`, { signal }))
        .items,
  });
}

/** Ends one user's authorization (the user's side: useRevokeOAuthGrant). */
export function useAdminRevokeOAuthGrant() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ appId, grantId }: { appId: number; grantId: number; userId: number }) =>
      api.delete<void>(`admin/oauth-apps/${appId}/grants/${grantId}`),
    onSettled: (_data, _err, { userId }) =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminOAuthApps }),
        qc.invalidateQueries({ queryKey: queryKeys.adminUserOAuthGrants(userId) }),
        qc.invalidateQueries({ queryKey: queryKeys.myOAuthGrants }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** GET /me/oauth-grants. */
export function useMyOAuthGrants() {
  return useQuery({
    queryKey: queryKeys.myOAuthGrants,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: OAuthGrant[] }>("me/oauth-grants", { signal })).items,
  });
}

export function useRevokeOAuthGrant() {
  return useOAuthMutation((id: number) => api.delete<void>(`me/oauth-grants/${id}`));
}
