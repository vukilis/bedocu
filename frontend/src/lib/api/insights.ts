import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { onLiveEvent } from "../live";
import { api } from "./client";
import { queryKeys } from "./keys";
import { LOCK_HEARTBEAT_MS, newLockToken } from "./locks";
import type { PresenceResponse, UserRef, ViewerInsights } from "./types";

/** Header that carries the read view's presence token on leave (Go: httpapi.PresenceTokenHeader). */
const PRESENCE_TOKEN_HEADER = "X-Presence-Token";

const PAGE_SIZE = 50;

/** Debounce of the presence refresh after a presence.changed event. */
const PRESENCE_REFRESH_MS = 1000;

/** Who read a note (write access and viewer insights on), last view first. */
export function useViewerInsights(docId: number, opts?: { enabled?: boolean; live?: boolean }) {
  return useInfiniteQuery({
    queryKey: queryKeys.views(docId),
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams({ limit: String(PAGE_SIZE) });
      if (pageParam) qs.set("cursor", pageParam);
      return api.get<ViewerInsights>(`documents/${docId}/views?${qs}`, { signal });
    },
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    enabled: opts?.enabled ?? true,
    // While shown, keep the "online" rings current.
    refetchInterval: opts?.live ? LOCK_HEARTBEAT_MS : false,
  });
}

/**
 * Records one view of the note when the read view opens it (once per note,
 * only with viewer insights on). The server dedupes reopenings.
 */
export function useRecordView(docId: number, enabled: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    api.post<void>(`documents/${docId}/views`).then(
      () => qc.invalidateQueries({ queryKey: queryKeys.views(docId) }),
      () => {}, // best effort: a lost view is not worth an error toast
    );
  }, [docId, enabled, qc]);
}

const NOBODY: UserRef[] = [];

/** Who else has a note open right now (PUT .../presence). */
export interface Presence {
  /** Signed-in users, by username. */
  users: UserRef[];
  /** Guests on the note's public share page. */
  guests: number;
}

const NOBODY_THERE: Presence = { users: NOBODY, guests: 0 };

/**
 * The heartbeat loop of a presence token on `path`: PUT {token} on start,
 * every 30 s (the server's lease is 75 s), when the tab becomes visible and
 * when the page comes back from the back/forward cache; DELETE (keepalive)
 * on pagehide and unmount. `onAnswer` gets each PUT's answer. With
 * `liveDocId`, a presence.changed event for that note beats at once
 * (debounced), so the avatars follow without waiting for the next beat.
 */
function usePresenceLoop<T>(
  enabled: boolean,
  path: string,
  token: string,
  onAnswer?: (answer: T) => void,
  liveDocId?: number,
) {
  const answer = useRef(onAnswer);
  answer.current = onAnswer;
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    const beat = () =>
      void api.put<T>(path, { token }).then(
        (r) => live && answer.current?.(r),
        () => {}, // best effort: presence is a hint
      );
    const leave = () =>
      void api
        .delete<void>(path, { headers: { [PRESENCE_TOKEN_HEADER]: token }, keepalive: true })
        .catch(() => {});
    beat();
    const t = window.setInterval(beat, LOCK_HEARTBEAT_MS);
    const onVisible = () => document.visibilityState === "visible" && beat();
    const onPageShow = (e: PageTransitionEvent) => e.persisted && beat();
    let soon = 0;
    const off =
      liveDocId === undefined
        ? () => {}
        : onLiveEvent((e) => {
            if (e.type !== "presence.changed" || e.document_id !== liveDocId) return;
            window.clearTimeout(soon);
            soon = window.setTimeout(beat, PRESENCE_REFRESH_MS);
          });
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("pagehide", leave);
    window.addEventListener("pageshow", onPageShow);
    return () => {
      live = false;
      off();
      window.clearTimeout(soon);
      window.clearInterval(t);
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("pagehide", leave);
      window.removeEventListener("pageshow", onPageShow);
      leave();
    };
  }, [enabled, path, token, liveDocId]);
}

/**
 * Marks this read view as open on the note and returns who else has it open
 * now: signed-in users and guests on its public link. Both are empty unless
 * I may see the note's insights; with viewer insights off nothing is sent.
 */
export function usePresence(docId: number, enabled: boolean): Presence {
  const token = useMemo(() => newLockToken(), []);
  const [state, setState] = useState<{ docId: number } & Presence>();
  usePresenceLoop<PresenceResponse>(
    enabled,
    `documents/${docId}/presence`,
    token,
    (r) => setState({ docId, users: r.online, guests: r.guests ?? 0 }),
    docId,
  );
  return enabled && state?.docId === docId ? state : NOBODY_THERE;
}

/**
 * The public share page's heartbeat: counts this visitor as a guest of the
 * note while the page is open (nothing about who they are is sent).
 */
export function usePublicPresence(shareToken: string, enabled: boolean) {
  const token = useMemo(() => newLockToken(), []);
  usePresenceLoop<void>(enabled, `public/shares/${encodeURIComponent(shareToken)}/presence`, token);
}
