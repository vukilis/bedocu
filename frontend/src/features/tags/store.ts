// Which view the notes sidebar shows (project tree or tags), and the
// "#tag" chip clicks that open /tags. A tiny external store rather than
// React context: the chips live in Preview, which also renders where there
// is no sidebar (public share page), so it must not need a provider.
import { useSyncExternalStore } from "react";
import { loadJSON, saveJSON } from "@/lib/storage";

export type SidebarMode = "projects" | "tags";

const MODE_KEY = "sidebar-mode";

let mode: SidebarMode = loadJSON(MODE_KEY) === "tags" ? "tags" : "projects";
const listeners = new Set<() => void>();
const openListeners = new Set<(tag: string) => void>();

function setMode(next: SidebarMode) {
  if (next === mode) return;
  mode = next;
  saveJSON(MODE_KEY, next);
  for (const l of listeners) l();
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

export function setSidebarMode(next: SidebarMode) {
  setMode(next);
}

export function toggleSidebarMode() {
  setMode(mode === "tags" ? "projects" : "tags");
}

/** A "#tag" chip was clicked: the sidebar shows the Tags panel and the app opens /tags on that tag. */
export function openTag(tag: string) {
  setMode("tags");
  for (const l of openListeners) l(tag);
}

/** Called with the tag of every openTag (the app shell navigates to /tags). */
export function onOpenTag(l: (tag: string) => void) {
  openListeners.add(l);
  return () => {
    openListeners.delete(l);
  };
}

export function useSidebarMode(): SidebarMode {
  return useSyncExternalStore(subscribe, () => mode);
}
