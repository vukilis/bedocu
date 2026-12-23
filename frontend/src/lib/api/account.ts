import {
  infiniteQueryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { type CreationOptionsJSON, createPasskey } from "@/lib/webauthn";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  Identity,
  ImportConflict,
  ImportResult,
  LogEntry,
  LogFilter,
  Page,
  Passkey,
  PasskeyOptionsResponse,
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
 * Imports a backup zip (as BACKUP_URL makes it). Folders become projects:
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
          queryKeys.projects,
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
      // My name and avatar in the user hover cards.
      void qc.invalidateQueries({ queryKey: ["projectMembers"] });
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

/** Mails a code to the user's own email (503 mail_unavailable, 409 email_verified). */
export function useSendEmailVerification() {
  return useMutation({ mutationFn: () => api.post<void>("me/email/verify") });
}

/** Confirms the mailed code; answers the user with email_verified true. */
export function useConfirmEmailVerification() {
  return useMeMutation((code: string) => api.post<User>("me/email/verify/confirm", { code }));
}

/**
 * Changes the password; every other session of the user is signed out.
 * Without a password yet (User.has_password false) current_password is "".
 */
export function useChangePassword() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: PasswordChangeRequest) => api.put<void>("me/password", body),
    onSettled: () =>
      Promise.all([
        // has_password turns true after the first one.
        qc.invalidateQueries({ queryKey: queryKeys.me }),
        qc.invalidateQueries({ queryKey: queryKeys.mySessions }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** Accounts linked for sign-in (SSO providers; legacy "google" rows too). */
export function useMyIdentities() {
  return useQuery({
    queryKey: queryKeys.myIdentities,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Identity[] }>("me/identities", { signal })).items,
  });
}

/** Unlinks an identity (409 last_sign_in_method when it is the only way in). */
export function useUnlinkIdentity() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`me/identities/${id}`),
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.myIdentities }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** The signed-in user's passkeys. */
export function useMyPasskeys(enabled = true) {
  return useQuery({
    queryKey: queryKeys.myPasskeys,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Passkey[] }>("me/passkeys", { signal })).items,
    enabled,
  });
}

function usePasskeyMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.myPasskeys }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/**
 * Adds a passkey: asks the server for creation options, lets the browser
 * create the credential, then registers it under `name`. Rejects with
 * PasskeyCancelled when the user closes the browser's dialog.
 */
export function useAddPasskey() {
  return usePasskeyMutation(async (name: string) => {
    const { options } = await api.post<PasskeyOptionsResponse<CreationOptionsJSON>>(
      "me/passkeys/register/start",
    );
    const credential = await createPasskey(options);
    return api.post<Passkey>("me/passkeys/register/finish", { name, credential });
  });
}

/** Renames a passkey (400 invalid_name). */
export function useRenamePasskey() {
  return usePasskeyMutation(({ id, name }: { id: number; name: string }) =>
    api.patch<Passkey>(`me/passkeys/${id}`, { name }),
  );
}

/** Deletes a passkey (409 last_sign_in_method when it is the only way in). */
export function useDeletePasskey() {
  return usePasskeyMutation((id: number) => api.delete<void>(`me/passkeys/${id}`));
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

/** The filter part of a log query string. */
function logFilterParams(filter: LogFilter, qs = new URLSearchParams()): URLSearchParams {
  if (filter.from !== undefined) qs.set("from", String(filter.from));
  if (filter.to !== undefined) qs.set("to", String(filter.to));
  if (filter.level) qs.set("level", filter.level);
  if (filter.category) qs.set("category", filter.category);
  if (filter.action) qs.set("action", filter.action);
  if (filter.user_id !== undefined) qs.set("user_id", String(filter.user_id));
  return qs;
}

/** The query string of a log request (exported for tests). */
export function logQuery(filter: LogFilter, cursor: string | null, limit = 50): string {
  const qs = logFilterParams(filter, new URLSearchParams({ limit: String(limit) }));
  if (cursor) qs.set("cursor", cursor);
  return qs.toString();
}

/**
 * Admin → Logs CSV download of every entry matching filter (v6.0.0). A plain
 * link: the browser streams the file itself (GET needs no CSRF header).
 */
export function logExportUrl(filter: LogFilter): string {
  const qs = logFilterParams(filter).toString();
  return `/api/v1/admin/logs/export${qs ? `?${qs}` : ""}`;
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
