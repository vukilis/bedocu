// The open tabs of this browser window: state, storage and the router glue.
// The route decides what is on screen; TabsProvider follows it (syncTab) and
// every tab action is an ordinary navigation, so Back, reload, the editor's
// LeaveGuard and its autosave flush work as for any link.
import { useNavigate, useRouter, useRouterState } from "@tanstack/react-router";
import {
  createContext,
  type MouseEvent,
  type ReactNode,
  useContext,
  useLayoutEffect,
  useMemo,
  useSyncExternalStore,
} from "react";
import { toast } from "sonner";
import { parseDocumentSearch, parseNoteHref } from "@/features/documents/split";
import { useResolveNotePath } from "@/features/documents/split-nav";
import { sectionAreaOf } from "@/features/sidebar/sections";
import { useSidebar } from "@/features/sidebar/sidebar-context";
import { usePreferences } from "@/lib/api/preferences";
import { DOCS_PREFIX } from "@/lib/doc-path";
import { isMac } from "@/lib/shortcuts";
import { loadJSON, loadSessionJSON, saveJSON, saveSessionJSON } from "@/lib/storage";
import {
  addTab,
  leaveTabs,
  moveTab,
  type NoteTab,
  neighbor,
  parseTabs,
  removeTabs,
  setPinned,
  setProject,
  stepTab,
  syncTab,
  type TabsState,
} from "./tabs";

/** Closed tabs that can be reopened (this page load only). */
const MAX_CLOSED = 20;

/**
 * Tabs per user id, so two users of one browser never see each other's; only
 * ids are stored, no titles. sessionStorage keeps each browser window's own
 * tabs over a reload, localStorage gives a new window the last ones.
 */
class TabStore {
  state: TabsState;
  private closed: { tab: NoteTab; index: number }[] = [];
  /** Tabs to close once the navigation away from them went through. */
  private closing: { token: string; ids: readonly number[] } | null = null;
  private readonly listeners = new Set<() => void>();
  private readonly key: string;

  constructor(userId: number) {
    this.key = `tabs:${userId}`;
    this.state = {
      tabs: parseTabs(loadSessionJSON(this.key) ?? loadJSON(this.key)),
      active: null,
    };
  }

  subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  };
  get = () => this.state;

  update(fn: (s: TabsState) => TabsState) {
    const next = fn(this.state);
    if (next === this.state) return;
    const changed = next.tabs !== this.state.tabs;
    this.state = next;
    if (changed) {
      saveSessionJSON(this.key, next.tabs);
      saveJSON(this.key, next.tabs);
    }
    for (const fn of this.listeners) fn();
  }

  close(ids: readonly number[]) {
    this.state.tabs.forEach((tab, index) => {
      if (ids.includes(tab.id)) this.closed.push({ tab, index });
    });
    this.closed = this.closed.slice(-MAX_CLOSED);
    this.update((s) => removeTabs(s, ids));
  }

  /** Closes `ids` when a navigation carrying the returned token arrives. */
  closeLater(ids: readonly number[]): string {
    const token = crypto.randomUUID();
    this.closing = { token, ids };
    return token;
  }

  arrived(token: string | undefined) {
    if (!token || this.closing?.token !== token) return;
    const { ids } = this.closing;
    this.closing = null;
    this.close(ids);
  }

  /** Puts the last closed tab back where it was. */
  reopen(): NoteTab | null {
    for (let c = this.closed.pop(); c; c = this.closed.pop()) {
      const { tab, index } = c;
      if (this.state.tabs.some((t) => t.id === tab.id)) continue;
      this.update((s) => moveTab(addTab(s, tab), tab.id, index));
      return tab;
    }
    return null;
  }
}

interface TabActions {
  /** False on phones and with tabs turned off: no tab bar, notes open as plain pages. */
  enabled: boolean;
  store: TabStore;
  /** Opens a note in its own tab; in the background unless `show`. */
  open: (id: number, show?: boolean) => void;
  activate: (tab: NoteTab) => void;
  /** Closes tabs; if the one on screen goes, shows `next` or its neighbour. */
  close: (ids: readonly number[], next?: NoteTab) => void;
  /** Drops a note's tab without navigating (the note was archived here). */
  forget: (id: number) => void;
  step: (by: 1 | -1) => void;
  reopen: () => void;
  pin: (id: number, pinned: boolean) => void;
  move: (id: number, to: number) => void;
  setProject: (id: number, pid: number) => void;
}

const TabsContext = createContext<TabActions | null>(null);

export function useTabs(): TabActions {
  const ctx = useContext(TabsContext);
  if (!ctx) throw new Error("useTabs must be used inside <TabsProvider>");
  return ctx;
}

export function useTabsState(): TabsState {
  const { store } = useTabs();
  return useSyncExternalStore(store.subscribe, store.get);
}

/** Router options that show a tab's note with its split view (/d/<id> redirects to the path). */
export function tabLink(tab: Pick<NoteTab, "id" | "split" | "pane">) {
  return {
    to: "/d/$docId" as const,
    params: { docId: String(tab.id) },
    search:
      tab.split === undefined ? {} : { split: tab.split, ...(tab.pane && { pane: tab.pane }) },
  };
}

export function TabsProvider({ userId, children }: { userId: number; children: ReactNode }) {
  // Off until the preferences are known, so that someone without tabs never
  // sees the bar flash; a failed request means the default, on.
  const prefs = usePreferences();
  const on = !prefs.isPending && prefs.data?.show_tabs !== false;
  const enabled = useSidebar().isDesktop && on;
  const navigate = useNavigate();
  const store = useMemo(() => new TabStore(userId), [userId]);
  useFollowRoute(store, enabled);

  const value = useMemo<TabActions>(() => {
    const activate = (tab: NoteTab) => {
      if (tab.id !== store.state.active) void navigate(tabLink(tab));
    };
    return {
      enabled,
      store,
      activate,
      open: (id, show = false) => {
        if (enabled) store.update((s) => addTab(s, { id }));
        const tab = store.state.tabs.find((t) => t.id === id);
        if (show) {
          if (enabled && tab) activate(tab);
          else void navigate(tabLink({ id }));
        }
      },
      close: (ids, next) => {
        const { active } = store.state;
        if (active === null || !ids.includes(active)) {
          store.close(ids);
          return;
        }
        // The tab goes only when the note is really left: LeaveGuard may
        // keep the user in an editor with unsaved changes.
        const state = { closeTabs: store.closeLater(ids) };
        const to = next ?? neighbor(store.state, ids);
        void navigate(to ? { ...tabLink(to), state } : { to: "/", state });
      },
      forget: (id) => store.update((s) => removeTabs(s, [id])),
      step: (by) => {
        const tab = stepTab(store.state, by);
        if (tab) activate(tab);
      },
      reopen: () => {
        const tab = store.reopen();
        if (tab) activate(tab);
      },
      pin: (id, pinned) => store.update((s) => setPinned(s, id, pinned)),
      move: (id, to) => store.update((s) => moveTab(s, id, to)),
      setProject: (id, pid) => store.update((s) => setProject(s, id, pid)),
    };
  }, [enabled, store, navigate]);

  return <TabsContext value={value}>{children}</TabsContext>;
}

/** Keeps the active tab on the note the URL shows. */
function useFollowRoute(store: TabStore, enabled: boolean) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const docId = useRouterState({ select: (s) => s.location.state.docId });
  const closeTabs = useRouterState({ select: (s) => s.location.state.closeTabs });
  const split = useRouterState({
    select: (s) => parseDocumentSearch(s.location.search as Record<string, unknown>).split,
  });
  const pane = useRouterState({
    select: (s) => parseDocumentSearch(s.location.search as Record<string, unknown>).pane,
  });
  useLayoutEffect(() => {
    if (!enabled) {
      store.update(leaveTabs);
      return;
    }
    store.arrived(closeTabs);
    if (path.startsWith(DOCS_PREFIX)) {
      // Without an id the path is still being resolved; the id follows.
      if (docId) store.update((s) => syncTab(s, { id: docId, split, pane }));
      return;
    }
    const d = /^\/d\/(\d+)\/?$/.exec(path);
    if (d) {
      // On its way to the readable path, or a note that can't be shown
      // (only its own tab, if any, is marked then).
      const id = Number(d[1]);
      store.update((s) => (s.tabs.some((t) => t.id === id) ? syncTab(s, { id, split, pane }) : s));
      return;
    }
    store.update(leaveTabs);
  }, [store, enabled, path, docId, closeTabs, split, pane]);
}

/**
 * Click handlers for the app shell: a middle click or Ctrl/Cmd+click on any
 * link to a note opens it in a background tab here instead of a new browser
 * tab (Ctrl/Cmd+Shift+click still does that).
 */
export function useTabLinkClicks() {
  const { enabled, open } = useTabs();
  const resolve = useResolveNotePath();
  const router = useRouter();
  const openBehind = (id: number) => {
    open(id);
    // Settings and Admin hide the tab bar, so say that it worked.
    if (sectionAreaOf(router.state.location.pathname)) toast.success("Opened in a new tab");
  };
  const onClick = (e: MouseEvent) => {
    if (!enabled || e.defaultPrevented || e.shiftKey || e.altKey) return;
    if (e.button !== 1 && !(e.button === 0 && (isMac ? e.metaKey : e.ctrlKey))) return;
    const a = e.target instanceof Element ? e.target.closest("a") : null;
    if (!a || a.target || a.hasAttribute("download") || a.closest("[data-tab-bar]")) return;
    const link = parseNoteHref(a.getAttribute("href") ?? "");
    if (!link) return;
    e.preventDefault();
    e.stopPropagation();
    // Sidebar rows name their note: in split view their href is the left note's.
    const own = Number(a.dataset.docId);
    if (own > 0) openBehind(own);
    else if (link.kind === "id") openBehind(link.id);
    else resolve(link.splat).then(openBehind, () => toast.error("Could not open the note."));
  };
  return { onClickCapture: onClick, onAuxClickCapture: onClick };
}
