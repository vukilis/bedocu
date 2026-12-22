// Live events (v8.0.0): one EventSource per tab on /api/v1/events while
// signed in. Each event invalidates the TanStack Query keys it makes stale
// (a table below, no per-type components); `resync` invalidates everything.
// While the stream is connected the unread and lock polls stop
// (useLiveConnected); when it is down they poll as before. Small and free
// of UI imports: the app shell mounts it, so it is part of the entry chunk.
import type { Query, QueryClient, QueryKey } from "@tanstack/react-query";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useSyncExternalStore } from "react";
import { API_BASE } from "./api/client";
import { queryKeys } from "./api/keys";
import type { LiveEvent } from "./api/types";

/** What one event makes stale. */
export interface Invalidation {
  /** Query key prefixes to invalidate. */
  keys: QueryKey[];
  /**
   * Note details (GET /documents/{id}, exact) to invalidate; "all" = every
   * per-note query. An editor open in this tab is never refetched by it.
   */
  docs: number[] | "all";
}

const ids = (...xs: (number | undefined)[]) =>
  [...new Set(xs.filter((x): x is number => typeof x === "number" && x > 0))] as number[];

/** Lists of notes that show changes of notes anywhere (recent, calendar, tags, search). */
const NOTE_LISTS: QueryKey[] = [
  ["recentDocuments"],
  queryKeys.calendarAll,
  queryKeys.tagsAll,
  ["search"],
];

/** Backlinks of every note: a link to a note may start or stop resolving. */
const BACKLINKS: QueryKey = ["documents", "*backlinks"];

function projectLists(e: LiveEvent): QueryKey[] {
  return ids(e.project_id, e.prev_project_id).map((p) => queryKeys.projectDocuments(p));
}

function collectionLists(e: LiveEvent): QueryKey[] {
  return ids(e.project_id, e.prev_project_id).map((p) => queryKeys.collections(p));
}

/** Pure: the queries an event makes stale. Unknown types change nothing. */
export function liveInvalidations(e: LiveEvent): Invalidation {
  const area = e.type.slice(0, e.type.indexOf("."));
  const doc = ids(e.document_id);
  switch (e.type) {
    case "document.updated": {
      // Content-only saves leave the sidebar row as it is (sorted by title).
      const row = !e.fields || e.fields.some((f) => f !== "content");
      return {
        keys: [
          ...(row ? projectLists(e) : []),
          ...NOTE_LISTS,
          ...doc.flatMap((d) => [queryKeys.versions(d)]),
          BACKLINKS,
        ],
        docs: doc,
      };
    }
    case "document.created":
      return { keys: [...projectLists(e), ...NOTE_LISTS, BACKLINKS], docs: [] };
    case "document.moved":
      return {
        keys: [...projectLists(e), ...NOTE_LISTS, BACKLINKS, queryKeys.projects],
        docs: doc,
      };
    case "document.archived":
    case "document.restored":
    case "document.deleted":
      return {
        keys: [
          ...projectLists(e),
          ...NOTE_LISTS,
          BACKLINKS,
          queryKeys.archiveAll,
          queryKeys.notificationsAll,
          ...doc.flatMap((d) => [queryKeys.shares(d), queryKeys.documentLock(d)]),
          queryKeys.adminShares,
        ],
        docs: doc,
      };
  }
  switch (area) {
    case "collection":
    case "folder":
      // Renames and moves change the paths of every note inside.
      return {
        keys: [
          ...collectionLists(e),
          ...projectLists(e),
          ...NOTE_LISTS,
          queryKeys.archiveAll,
          queryKeys.permissionsAll,
          queryKeys.projects,
        ],
        docs: e.type.endsWith(".created") ? [] : "all",
      };
    case "project":
      if (e.type === "project.created") return { keys: [queryKeys.projects], docs: [] };
      return {
        keys: [
          queryKeys.projects,
          ...collectionLists(e),
          ...projectLists(e),
          ...NOTE_LISTS,
          queryKeys.archiveAll,
          queryKeys.attachmentsAll,
          queryKeys.templatesAll,
          queryKeys.permissionsAll,
        ],
        docs: "all",
      };
    case "access":
      // Who may see what changed: everything that depends on it.
      return {
        keys: [
          queryKeys.projects,
          queryKeys.projectDocumentsAll,
          queryKeys.collectionsAll,
          queryKeys.permissionsAll,
          ["projectMembers"],
          ...NOTE_LISTS,
          queryKeys.archiveAll,
          queryKeys.attachmentsAll,
          queryKeys.templatesAll,
          queryKeys.notificationsAll,
        ],
        docs: "all",
      };
    case "template":
      return { keys: [queryKeys.templatesAll], docs: [] };
    case "tag":
      return { keys: [queryKeys.tagsAll, ["search"]], docs: [] };
    case "share":
      return { keys: [...doc.map((d) => queryKeys.shares(d)), queryKeys.adminShares], docs: [] };
    case "lock":
      // The sidebar rows carry who is editing.
      return { keys: [...doc.map((d) => queryKeys.documentLock(d)), ...projectLists(e)], docs: [] };
    case "notification":
      return { keys: [queryKeys.notificationsAll], docs: [] };
    case "presence":
      return { keys: doc.map((d) => queryKeys.views(d)), docs: [] };
    case "presentation":
      // presentation.slide is followed by the presenting overlay (onLiveEvent).
      if (e.type === "presentation.slide") return { keys: [], docs: [] };
      return { keys: doc.map((d) => queryKeys.presentation(d)), docs: [] };
  }
  return { keys: [], docs: [] };
}

/** Every event type the stream may send (EventSource needs a listener per name). */
const EVENT_TYPES = [
  "document.created",
  "document.updated",
  "document.moved",
  "document.archived",
  "document.restored",
  "document.deleted",
  "collection.created",
  "collection.updated",
  "collection.moved",
  "collection.deleted",
  "folder.renamed",
  "folder.moved",
  "project.created",
  "project.updated",
  "project.deleted",
  "access.changed",
  "template.created",
  "template.updated",
  "template.deleted",
  "tag.renamed",
  "tag.removed",
  "share.created",
  "share.updated",
  "share.revoked",
  "share.expired",
  "lock.acquired",
  "lock.released",
  "notification.created",
  "notification.read",
  "notification.deleted",
  "notification.seen",
  "presence.changed",
  "presentation.started",
  "presentation.ended",
  "presentation.slide",
];

// --- state shared by the tab ------------------------------------------------

let connected = false;
const stateListeners = new Set<() => void>();
const eventListeners = new Set<(e: LiveEvent) => void>();
/** Notes open in an editor in this tab (ref-counted). */
const editing = new Map<number, number>();

function setConnected(v: boolean) {
  if (connected === v) return;
  connected = v;
  for (const l of stateListeners) l();
}

/** Whether the event stream is up: polls that it replaces stop meanwhile. */
export function useLiveConnected(): boolean {
  return useSyncExternalStore(
    (l) => {
      stateListeners.add(l);
      return () => stateListeners.delete(l);
    },
    () => connected,
    () => false,
  );
}

/** Calls fn with every event of the stream (presence, presentations). Returns the unsubscribe. */
export function onLiveEvent(fn: (e: LiveEvent) => void): () => void {
  eventListeners.add(fn);
  return () => eventListeners.delete(fn);
}

/** Marks a note as open in an editor of this tab: events never refetch its detail under it. */
export function useLiveEditing(docId: number, enabled = true) {
  useEffect(() => {
    if (!enabled) return;
    editing.set(docId, (editing.get(docId) ?? 0) + 1);
    return () => {
      const n = (editing.get(docId) ?? 1) - 1;
      if (n > 0) editing.set(docId, n);
      else editing.delete(docId);
    };
  }, [docId, enabled]);
}

// --- applying invalidations ---------------------------------------------------

/** A per-note detail query (["documents", id]). */
function detailId(key: QueryKey): number | null {
  return key.length === 2 && key[0] === "documents" && typeof key[1] === "number" ? key[1] : null;
}

const BATCH_MS = 100;
let pending: { keys: Map<string, QueryKey>; docs: Set<number>; all: boolean } | null = null;

function queue(qc: QueryClient, inv: Invalidation) {
  if (inv.keys.length === 0 && inv.docs !== "all" && inv.docs.length === 0) return;
  if (!pending) {
    pending = { keys: new Map(), docs: new Set(), all: false };
    window.setTimeout(() => flush(qc), BATCH_MS);
  }
  for (const k of inv.keys) pending.keys.set(JSON.stringify(k), k);
  if (inv.docs === "all") pending.all = true;
  else for (const d of inv.docs) pending.docs.add(d);
}

function flush(qc: QueryClient) {
  const p = pending;
  pending = null;
  if (!p) return;
  for (const key of p.keys.values()) {
    if (key === BACKLINKS) {
      void qc.invalidateQueries({
        predicate: (q) => q.queryKey[0] === "documents" && q.queryKey[2] === "backlinks",
      });
    } else {
      void qc.invalidateQueries({ queryKey: key });
    }
  }
  if (p.all || p.docs.size > 0) {
    const hit = (q: Query) => {
      const id = q.queryKey[0] === "documents" ? q.queryKey[1] : null;
      if (typeof id !== "number") return false;
      return p.all || (p.docs.has(id) && detailId(q.queryKey) === id);
    };
    // An editor open here keeps its draft: its query is only marked stale
    // (the editor's lock loop and If-Match handle changes by others).
    void qc.invalidateQueries({
      predicate: (q) => hit(q) && !editing.has(detailId(q.queryKey) ?? 0),
    });
    for (const id of editing.keys()) {
      if (p.all || p.docs.has(id)) {
        void qc.invalidateQueries({
          queryKey: queryKeys.document(id),
          exact: true,
          refetchType: "none",
        });
      }
    }
  }
}

function invalidateAll(qc: QueryClient) {
  void qc.invalidateQueries({
    predicate: (q) => !editing.has(detailId(q.queryKey) ?? 0),
  });
}

// --- the connection -----------------------------------------------------------

const MAX_BACKOFF_MS = 30_000;

function myId(qc: QueryClient): number | undefined {
  return qc.getQueryData<{ id: number } | null>(queryKeys.me)?.id;
}

/**
 * Opens the stream and keeps it open (reconnecting with backoff and the
 * last seen id, so the server replays what was missed). Returns the stop
 * function.
 */
function startLive(qc: QueryClient): () => void {
  let es: EventSource | null = null;
  let lastId = "";
  let attempt = 0;
  let timer = 0;
  let stopped = false;

  const onEvent = (ev: MessageEvent<string>) => {
    if (ev.lastEventId) lastId = ev.lastEventId;
    let e: LiveEvent;
    try {
      e = JSON.parse(ev.data) as LiveEvent;
    } catch {
      return;
    }
    if (typeof e.type !== "string") e.type = ev.type;
    // My own save from an editor in this tab: its mutation already updated
    // the caches, so autosaves don't refetch the sidebar every second.
    const own =
      e.type === "document.updated" &&
      e.document_id !== undefined &&
      editing.has(e.document_id) &&
      e.actor_id !== undefined &&
      e.actor_id === myId(qc);
    if (!own) queue(qc, liveInvalidations(e));
    for (const l of eventListeners) l(e);
  };

  const connect = () => {
    timer = 0;
    if (stopped) return;
    const qs = lastId ? `?last_event_id=${encodeURIComponent(lastId)}` : "";
    const src = new EventSource(`${API_BASE}/events${qs}`);
    es = src;
    src.addEventListener("hello", (ev) => {
      if (ev.lastEventId) lastId = ev.lastEventId;
      attempt = 0;
      setConnected(true);
    });
    src.addEventListener("resync", (ev) => {
      if (ev.lastEventId) lastId = ev.lastEventId;
      invalidateAll(qc);
    });
    for (const t of EVENT_TYPES) src.addEventListener(t, onEvent);
    src.onerror = () => {
      if (es !== src) return;
      // Reconnect ourselves (also after an HTTP error, where EventSource gives up).
      src.close();
      es = null;
      setConnected(false);
      schedule();
    };
  };

  const schedule = () => {
    if (stopped || timer) return;
    const base = Math.min(MAX_BACKOFF_MS, 1000 * 2 ** attempt);
    attempt++;
    timer = window.setTimeout(connect, base / 2 + Math.random() * (base / 2));
  };

  // Back online: try at once instead of waiting out the backoff.
  const onOnline = () => {
    if (es || stopped) return;
    window.clearTimeout(timer);
    attempt = 0;
    connect();
  };

  window.addEventListener("online", onOnline);
  connect();
  return () => {
    stopped = true;
    window.removeEventListener("online", onOnline);
    window.clearTimeout(timer);
    es?.close();
    es = null;
    setConnected(false);
  };
}

/** Keeps the tab's event stream open while mounted (the signed-in app shell). */
export function useLiveEvents(enabled: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled || typeof EventSource === "undefined") return;
    return startLive(qc);
  }, [qc, enabled]);
}
