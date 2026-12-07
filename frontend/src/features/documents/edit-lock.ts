import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { queryKeys } from "@/lib/api/keys";
import {
  acquireLock,
  LOCK_HEARTBEAT_MS,
  lockHolder,
  newLockToken,
  releaseLock,
} from "@/lib/api/locks";
import type { LockInfo } from "@/lib/api/types";

export type EditLockState =
  | { status: "pending" }
  | { status: "held" }
  /** Another editor holds the lock; lost = this editor had it and it was taken over. */
  | { status: "blocked"; holder: LockInfo; lost: boolean };

export interface EditLock {
  state: EditLockState;
  /** This editor's token, sent with every save (X-Lock-Token). */
  token: string;
  /** Takes the lock over from the other editor. */
  takeOver: () => Promise<void>;
  /** A save was refused with 423: another editor has the lock now. */
  lost: (holder: LockInfo) => void;
}

/**
 * The edit lock of one open editor (see internal/locks). Taken when the
 * editor opens, renewed every LOCK_HEARTBEAT_MS and when the tab becomes
 * visible again, released when the editor closes or the page goes away.
 *
 * While another editor holds it, the same heartbeat tries to take it, so the
 * editor unlocks itself once the other one closes; meanwhile the note is
 * refetched so a clean draft follows the other editor's saves. Errors other
 * than 423 leave editing on: the server still checks every save.
 */
export function useEditLock(docId: number, enabled: boolean): EditLock {
  const qc = useQueryClient();
  const [token] = useState(newLockToken);
  const [state, setState] = useState<EditLockState>({ status: "pending" });
  const stateRef = useRef(state);
  stateRef.current = state;

  const lost = useCallback((holder: LockInfo) => {
    setState((s) => ({
      status: "blocked",
      holder,
      lost: s.status === "held" || (s.status === "blocked" && s.lost),
    }));
  }, []);

  const acquire = useCallback(
    async (force: boolean) => {
      try {
        await acquireLock(docId, token, force);
        if (stateRef.current.status === "blocked") {
          // Back from blocked: start from what the other editor saved.
          void qc.invalidateQueries({ queryKey: queryKeys.document(docId), exact: true });
        }
        setState({ status: "held" });
      } catch (err) {
        const holder = lockHolder(err);
        if (holder) {
          lost(holder);
          void qc.invalidateQueries({ queryKey: queryKeys.document(docId), exact: true });
        } else if (stateRef.current.status === "pending") {
          setState({ status: "held" });
        }
      }
      void qc.invalidateQueries({ queryKey: queryKeys.documentLock(docId) });
    },
    [docId, token, qc, lost],
  );

  useEffect(() => {
    if (!enabled) return;
    void acquire(false);
    const t = window.setInterval(() => void acquire(false), LOCK_HEARTBEAT_MS);
    // Timers of hidden tabs are throttled (and stop while the computer
    // sleeps): catch up when the tab is shown again.
    const onVisible = () => {
      if (document.visibilityState === "visible") void acquire(false);
    };
    // Closing or reloading the tab: let the next editor in at once. A page
    // restored from the back/forward cache takes the lock again.
    const onPageHide = () => void releaseLock(docId, token).catch(() => {});
    const onPageShow = (e: PageTransitionEvent) => {
      if (e.persisted) void acquire(false);
    };
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("pagehide", onPageHide);
    window.addEventListener("pageshow", onPageShow);
    return () => {
      window.clearInterval(t);
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("pagehide", onPageHide);
      window.removeEventListener("pageshow", onPageShow);
      void releaseLock(docId, token)
        .catch(() => {})
        .finally(() => void qc.invalidateQueries({ queryKey: queryKeys.documentLock(docId) }));
    };
  }, [enabled, acquire, docId, token, qc]);

  const takeOver = useCallback(() => acquire(true), [acquire]);
  return { state, token, takeOver, lost };
}
