import { useQuery } from "@tanstack/react-query";
import { useLiveConnected } from "../live";
import { useMe } from "./auth";
import { api, isApiError } from "./client";
import { queryKeys } from "./keys";
import type { LockInfo, UserRef } from "./types";

/** Header that carries the editor's lock token on saves (Go: httpapi.LockTokenHeader). */
export const LOCK_TOKEN_HEADER = "X-Lock-Token";

/** How often an open editor renews its lock (the server's lease is 2 min). */
export const LOCK_HEARTBEAT_MS = 30_000;

/**
 * A random token for one open editor: 32 hex characters. Not
 * crypto.randomUUID, which only exists in secure contexts (plain-http LAN
 * installs have none).
 */
export function newLockToken(): string {
  const b = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

/** PUT /documents/{id}/lock: take or renew the lock; force takes it over. Throws 423 document_locked if another editor holds it. */
export function acquireLock(docId: number, token: string, force = false) {
  return api.put<{ lock: LockInfo }>(`documents/${docId}/lock`, { token, force });
}

/** DELETE /documents/{id}/lock: release this editor's lock. keepalive lets it outlive the page. */
export function releaseLock(docId: number, token: string) {
  return api.delete<void>(`documents/${docId}/lock`, {
    headers: { [LOCK_TOKEN_HEADER]: token },
    keepalive: true,
  });
}

/**
 * Who is editing the note (GET /documents/{id}/lock): refreshed every
 * heartbeat while shown and the event stream is down, else by lock events.
 */
export function useDocumentLock(docId: number, enabled: boolean) {
  const live = useLiveConnected();
  return useQuery({
    queryKey: queryKeys.documentLock(docId),
    queryFn: ({ signal }) =>
      api.get<{ lock: LockInfo | null }>(`documents/${docId}/lock`, { signal }),
    select: (r) => r.lock,
    enabled,
    staleTime: 0,
    refetchInterval: live ? false : LOCK_HEARTBEAT_MS,
  });
}

/**
 * The user editing a note if it is someone else, else null. The user's own
 * editor (any tab) doesn't block moving or archiving the note.
 */
export function useOtherEditor(editing: UserRef | null | undefined): UserRef | null {
  const me = useMe().data;
  return editing && editing.id !== me?.id ? editing : null;
}

/** The lock holder from a 423 document_locked error, or null for any other error. */
export function lockHolder(error: unknown): LockInfo | null {
  if (!isApiError(error) || error.code !== "document_locked") return null;
  const body = error.body;
  if (typeof body === "object" && body !== null && "lock" in body) {
    return body.lock as LockInfo;
  }
  return null;
}
