// Document tabs (v8.2.0): the pure state behind the tab bar. A tab is only a
// reference to a note (at most one tab per note); the route stays the source
// of truth for what is on screen, and syncTab follows it. Pinned tabs come
// first in the list. No React, no storage.

export interface NoteTab {
  /** The note (the left one while split view is open). */
  id: number;
  /** The note's project as last seen: its document list gives the tab's title. */
  pid?: number;
  pinned?: true;
  /** Split view as it was in this tab: the right note and the selected pane. */
  split?: number;
  pane?: "right";
  /** Larger = used more recently; picks the tab to drop at MAX_TABS. */
  used: number;
}

export interface TabsState {
  tabs: readonly NoteTab[];
  /** The tab on screen; null on pages that show no note. */
  active: number | null;
}

/** The note on screen, as the URL says it. */
export interface NoteLocation {
  id: number;
  split?: number;
  pane?: "right";
}

export const EMPTY_TABS: TabsState = { tabs: [], active: null };

/** Opening one more drops the least recently used tab that isn't pinned. */
export const MAX_TABS = 20;

function nextUse(tabs: readonly NoteTab[]): number {
  return tabs.reduce((max, t) => Math.max(max, t.used), 0) + 1;
}

function pinnedCount(tabs: readonly NoteTab[]): number {
  return tabs.filter((t) => t.pinned).length;
}

/** The tab with the split view of `loc` (dropped when it has none). */
function at(tab: NoteTab, loc: NoteLocation, used: number): NoteTab {
  const { split: _s, pane: _p, ...rest } = tab;
  return {
    ...rest,
    used,
    ...(loc.split !== undefined ? { split: loc.split } : {}),
    ...(loc.split !== undefined && loc.pane ? { pane: loc.pane } : {}),
  };
}

/** Drops least recently used tabs above MAX_TABS; never pinned ones or `keep`. */
function capped(tabs: readonly NoteTab[], keep: readonly (number | null)[]): readonly NoteTab[] {
  let out = tabs;
  while (out.length > MAX_TABS) {
    const drop = out
      .filter((t) => !t.pinned && !keep.includes(t.id))
      .reduce<NoteTab | null>((old, t) => (old === null || t.used < old.used ? t : old), null);
    if (!drop) break;
    out = out.filter((t) => t !== drop);
  }
  return out;
}

/** Inserts a tab right after `after` (else at the end), but never among the pinned ones. */
function insert(tabs: readonly NoteTab[], tab: NoteTab, after: number | null): readonly NoteTab[] {
  const i = tabs.findIndex((t) => t.id === after);
  const pos = i < 0 ? tabs.length : Math.max(i + 1, pinnedCount(tabs));
  return [...tabs.slice(0, pos), tab, ...tabs.slice(pos)];
}

/**
 * Follows a navigation to a note: its own tab becomes the active one; a note
 * without a tab replaces the active tab's note, or gets a new tab when the
 * active tab is pinned or no note was on screen.
 */
export function syncTab(state: TabsState, loc: NoteLocation): TabsState {
  const { tabs, active } = state;
  const own = tabs.find((t) => t.id === loc.id);
  if (own && active === loc.id && own.split === loc.split && own.pane === loc.pane) return state;
  const used = nextUse(tabs);
  if (own) {
    return { tabs: tabs.map((t) => (t === own ? at(t, loc, used) : t)), active: loc.id };
  }
  const tab = at({ id: loc.id, used }, loc, used);
  const cur = tabs.find((t) => t.id === active);
  if (cur && !cur.pinned) {
    return { tabs: tabs.map((t) => (t === cur ? tab : t)), active: loc.id };
  }
  return { tabs: capped(insert(tabs, tab, active), [loc.id]), active: loc.id };
}

/** No note is on screen (home, calendar, settings, ...); the tabs stay. */
export function leaveTabs(state: TabsState): TabsState {
  return state.active === null ? state : { ...state, active: null };
}

/** Adds a tab in the background, next to the active one; a note that has one keeps it. */
export function addTab(state: TabsState, tab: Omit<NoteTab, "used">): TabsState {
  if (state.tabs.some((t) => t.id === tab.id)) return state;
  const added: NoteTab = { ...tab, used: nextUse(state.tabs) };
  const tabs = insert(state.tabs, added, tab.pinned ? null : state.active);
  return { ...state, tabs: capped(pinnedFirst(tabs), [tab.id, state.active]) };
}

function pinnedFirst(tabs: readonly NoteTab[]): readonly NoteTab[] {
  return [...tabs.filter((t) => t.pinned), ...tabs.filter((t) => !t.pinned)];
}

export function removeTabs(state: TabsState, ids: readonly number[]): TabsState {
  const tabs = state.tabs.filter((t) => !ids.includes(t.id));
  if (tabs.length === state.tabs.length) return state;
  const active = state.active !== null && ids.includes(state.active) ? null : state.active;
  return { tabs, active };
}

/**
 * The tab to show once `ids` are closed and the active one is among them:
 * the next remaining tab to its right, else to its left, else none.
 */
export function neighbor(state: TabsState, ids: readonly number[]): NoteTab | null {
  const i = state.tabs.findIndex((t) => t.id === state.active);
  const open = (t: NoteTab) => !ids.includes(t.id);
  return (
    state.tabs.slice(i + 1).find(open) ?? state.tabs.slice(0, Math.max(i, 0)).findLast(open) ?? null
  );
}

/** The tab `step` places from the active one, wrapping around; from no tab, the first or last. */
export function stepTab(state: TabsState, step: 1 | -1): NoteTab | null {
  const n = state.tabs.length;
  if (n === 0) return null;
  const i = state.tabs.findIndex((t) => t.id === state.active);
  if (i < 0) return state.tabs[step === 1 ? 0 : n - 1] ?? null;
  return state.tabs[(i + step + n) % n] ?? null;
}

/** The tabs "Close others" / "Close to the right" / "Close all" close: never pinned ones. */
export function closable(
  state: TabsState,
  which: "others" | "right" | "all",
  id: number,
): readonly number[] {
  const i = state.tabs.findIndex((t) => t.id === id);
  return state.tabs
    .filter((t, j) => !t.pinned && (which === "all" || (which === "others" ? j !== i : j > i)))
    .map((t) => t.id);
}

/** Pins (last of the pinned tabs) or unpins (first of the others) a tab. */
export function setPinned(state: TabsState, id: number, pinned: boolean): TabsState {
  const tab = state.tabs.find((t) => t.id === id);
  if (!tab || (tab.pinned === true) === pinned) return state;
  const { pinned: _, ...rest } = tab;
  const others = state.tabs.filter((t) => t !== tab);
  const pos = pinnedCount(others);
  const next: NoteTab = pinned ? { ...rest, pinned: true } : rest;
  return { ...state, tabs: [...others.slice(0, pos), next, ...others.slice(pos)] };
}

/** Moves a tab to position `to` of the list without it; stays among pinned or unpinned tabs. */
export function moveTab(state: TabsState, id: number, to: number): TabsState {
  const tab = state.tabs.find((t) => t.id === id);
  if (!tab) return state;
  const others = state.tabs.filter((t) => t !== tab);
  const pins = pinnedCount(others);
  const pos = tab.pinned
    ? Math.min(Math.max(to, 0), pins)
    : Math.min(Math.max(to, pins), others.length);
  const tabs = [...others.slice(0, pos), tab, ...others.slice(pos)];
  return tabs.every((t, i) => t === state.tabs[i]) ? state : { ...state, tabs };
}

export function setProject(state: TabsState, id: number, pid: number): TabsState {
  if (!state.tabs.some((t) => t.id === id && t.pid !== pid)) return state;
  return { ...state, tabs: state.tabs.map((t) => (t.id === id ? { ...t, pid } : t)) };
}

function positiveId(v: unknown): number | undefined {
  return typeof v === "number" && Number.isSafeInteger(v) && v > 0 ? v : undefined;
}

/** Reads stored tabs; anything malformed or repeated is dropped. */
export function parseTabs(v: unknown): readonly NoteTab[] {
  if (!Array.isArray(v)) return [];
  const out: NoteTab[] = [];
  for (const raw of v) {
    if (typeof raw !== "object" || raw === null) continue;
    const r = raw as Record<string, unknown>;
    const id = positiveId(r.id);
    if (id === undefined || out.some((t) => t.id === id)) continue;
    const pid = positiveId(r.pid);
    const split = positiveId(r.split);
    out.push({
      id,
      used: positiveId(r.used) ?? 1,
      ...(pid !== undefined ? { pid } : {}),
      ...(r.pinned === true ? { pinned: true } : {}),
      ...(split !== undefined ? { split } : {}),
      ...(split !== undefined && r.pane === "right" ? { pane: "right" } : {}),
    });
  }
  return capped(pinnedFirst(out), []);
}
