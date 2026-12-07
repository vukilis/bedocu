import {
  infiniteQueryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  ImportConflict,
  ImportResult,
  LogEntry,
  LogFilter,
  Page,
  PasswordChangeRequest,
  ProfilePatch,
  Session,
  User,
} from "./types";

// Self-service account API (Settings): profile, password, avatar, sessions,
// logs, account deletion and backup.

/** Streams a zip of every readable document and its attachments (GET, so a plain link works). */
export const BACKUP_URL = "/api/v1/me/backup";

/**
 * Imports a backup zip (as BACKUP_URL makes it). Folders become categories:
 * an existing one you can write when the slug matches, otherwise a new one.
 */
export function useImportBackup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ file, conflict }: { file: File; conflict: ImportConflict }) =>
      api.post<ImportResult>(`me/backup/import?conflict=${conflict}`, file),
    onSettled: () =>
      Promise.all(
        [
          queryKeys.categories,
          queryKeys.documentsAll,
          queryKeys.attachmentsAll,
          ["search"],
          queryKeys.logsAll,
        ].map((queryKey) => qc.invalidateQueries({ queryKey })),
      ),
  });
}

/** Mutations that answer with the new /me replace the cached user. */
function useMeMutation<TVars>(fn: (vars: TVars) => Promise<User>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (user) => {
      qc.setQueryData(queryKeys.me, user);
      void qc.invalidateQueries({ queryKey: queryKeys.logsAll });
    },
  });
}

export function useUpdateProfile() {
  return useMeMutation((patch: ProfilePatch) => api.patch<User>("me", patch));
}

export function useUploadAvatar() {
  return useMeMutation((file: File) => {
    const form = new FormData();
    form.append("file", file);
    return api.post<User>("me/avatar", form);
  });
}

export function useRemoveAvatar() {
  return useMeMutation(() => api.delete<User>("me/avatar"));
}

/** Changes the password; every other session of the user is signed out. */
export function useChangePassword() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: PasswordChangeRequest) => api.put<void>("me/password", body),
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.mySessions }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** Deletes the account. The caller clears the cache and goes to /login. */
export function useDeleteAccount() {
  return useMutation({
    mutationFn: (password: string) => api.delete<void>("me", { body: { password } }),
  });
}

export function useMySessions() {
  return useQuery({
    queryKey: queryKeys.mySessions,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Session[] }>("me/sessions", { signal })).items,
  });
}

function useSessionMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.mySessions }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

export function useRevokeMySession() {
  return useSessionMutation((id: number) => api.delete<void>(`me/sessions/${id}`));
}

/** Signs out every session except the current one. */
export function useRevokeOtherSessions() {
  return useSessionMutation(() => api.delete<{ revoked: number }>("me/sessions"));
}

/** The query string of a log request (exported for tests). */
export function logQuery(filter: LogFilter, cursor: string | null, limit = 50): string {
  const qs = new URLSearchParams({ limit: String(limit) });
  if (filter.from !== undefined) qs.set("from", String(filter.from));
  if (filter.to !== undefined) qs.set("to", String(filter.to));
  if (filter.level) qs.set("level", filter.level);
  if (filter.category) qs.set("category", filter.category);
  if (filter.user_id !== undefined) qs.set("user_id", String(filter.user_id));
  if (cursor) qs.set("cursor", cursor);
  return qs.toString();
}

export function logsQueryOptions(scope: "me" | "admin", filter: LogFilter) {
  const path = scope === "admin" ? "admin/logs" : "me/logs";
  return infiniteQueryOptions({
    queryKey: queryKeys.logs(scope, filter),
    queryFn: ({ pageParam, signal }) =>
      api.get<Page<LogEntry>>(`${path}?${logQuery(filter, pageParam)}`, { signal }),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
  });
}

/** The audit log, newest first: the user's own, or everyone's for admins (scope "admin"). */
export function useLogs(scope: "me" | "admin", filter: LogFilter, opts?: { enabled?: boolean }) {
  return useInfiniteQuery({ ...logsQueryOptions(scope, filter), enabled: opts?.enabled ?? true });
}
