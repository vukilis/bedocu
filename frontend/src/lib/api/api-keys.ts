import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { ApiKey, ApiKeyList, CreateApiKeyRequest, CreatedApiKey } from "./types";

// API keys (v9.0.0): the user's own (Settings → API keys) and, for admins,
// another user's (Admin → Users → details).

/** GET /me/api-keys: the keys, the scopes a new one can have, and the limits. */
export function useMyApiKeys() {
  return useQuery({
    queryKey: queryKeys.myApiKeys,
    queryFn: ({ signal }) => api.get<ApiKeyList>("me/api-keys", { signal }),
  });
}

function useApiKeyMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.myApiKeys }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** Creates a key; the answer is the only one that holds the key itself. */
export function useCreateApiKey() {
  return useApiKeyMutation((req: CreateApiKeyRequest) =>
    api.post<CreatedApiKey>("me/api-keys", req),
  );
}

export function useRenameApiKey() {
  return useApiKeyMutation(({ id, name }: { id: number; name: string }) =>
    api.patch<ApiKey>(`me/api-keys/${id}`, { name }),
  );
}

export function useRevokeApiKey() {
  return useApiKeyMutation((id: number) => api.delete<void>(`me/api-keys/${id}`));
}

/** GET /admin/users/{id}/api-keys. */
export function useAdminUserApiKeys(userId: number) {
  return useQuery({
    queryKey: queryKeys.adminUserApiKeys(userId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: ApiKey[] }>(`admin/users/${userId}/api-keys`, { signal })).items,
  });
}

export function useAdminRevokeApiKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ userId, keyId }: { userId: number; keyId: number }) =>
      api.delete<void>(`admin/users/${userId}/api-keys/${keyId}`),
    onSettled: (_data, _err, { userId }) =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminUserApiKeys(userId) }),
        qc.invalidateQueries({ queryKey: queryKeys.myApiKeys }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}
