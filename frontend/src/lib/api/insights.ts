import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { api } from "./client";
import { queryKeys } from "./keys";
import { LOCK_HEARTBEAT_MS, newLockToken } from "./locks";
import type { PresenceResponse, UserRef, ViewerInsights } from "./types";

/** Header that carries the read view's presence token on leave (Go: httpapi.PresenceTokenHeader). */
const PRESENCE_TOKEN_HEADER = "X-Presence-Token";

const PAGE_SIZE = 50;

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

/**
 * Marks this read view as open on the note (a heartbeat every 30 s; the
 * server's lease is 75 s) and returns the other users who have it open now.
 * The list is empty unless I may see the note's insights; with viewer
 * insights off nothing is sent at all.
 */
export function usePresence(docId: number, enabled: boolean): UserRef[] {
  const token = useMemo(() => newLockToken(), []);
  const [online, setOnline] = useState<{ docId: number; users: UserRef[] }>();
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    const beat = () =>
      api.put<PresenceResponse>(`documents/${docId}/presence`, { token }).then(
        (r) => live && setOnline({ docId, users: r.online }),
        () => {}, // best effort: presence is a hint
      );
    const leave = () =>
      void api
        .delete<void>(`documents/${docId}/presence`, {
          headers: { [PRESENCE_TOKEN_HEADER]: token },
          keepalive: true,
        })
        .catch(() => {});
    void beat();
    const t = window.setInterval(beat, LOCK_HEARTBEAT_MS);
    const onVisible = () => document.visibilityState === "visible" && void beat();
    // A page restored from the back/forward cache comes back online.
    const onPageShow = (e: PageTransitionEvent) => e.persisted && void beat();
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("pagehide", leave);
    window.addEventListener("pageshow", onPageShow);
    return () => {
      live = false;
      window.clearInterval(t);
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("pagehide", leave);
      window.removeEventListener("pageshow", onPageShow);
      leave();
    };
  }, [docId, enabled, token]);
  return enabled && online?.docId === docId ? online.users : NOBODY;
}
