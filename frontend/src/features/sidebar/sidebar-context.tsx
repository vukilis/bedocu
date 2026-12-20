import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import { toggleSidebarMode } from "@/features/tags/store";
import { loadJSON, saveJSON } from "@/lib/storage";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";

const COLLAPSED_KEY = "sidebar-collapsed";

/** DOM id of the sidebar region, for aria-controls on the toggle buttons. */
export const SIDEBAR_ID = "app-sidebar";

interface SidebarContextValue {
  /** At/above `md` the sidebar is inline; below it, an overlay sheet. */
  isDesktop: boolean;
  /** Desktop: the inline sidebar is hidden (persisted). */
  collapsed: boolean;
  /** Mobile: the overlay sheet is open. */
  mobileOpen: boolean;
  setMobileOpen: (open: boolean) => void;
  /** Hides/shows the sidebar for the current layout (desktop: collapse, mobile: sheet). */
  toggle: () => void;
  /** Whether the sidebar is currently visible. */
  open: boolean;
}

const SidebarContext = createContext<SidebarContextValue | null>(null);

export function SidebarProvider({ children }: { children: ReactNode }) {
  const isDesktop = useMediaQuery(DESKTOP_QUERY);
  const [collapsed, setCollapsed] = useState(() => loadJSON(COLLAPSED_KEY) === true);
  const [mobileOpen, setMobileOpen] = useState(false);

  useEffect(() => saveJSON(COLLAPSED_KEY, collapsed), [collapsed]);

  // Growing past the breakpoint with the sheet open must not leave it open
  // for the next time the window shrinks.
  useEffect(() => {
    if (isDesktop) setMobileOpen(false);
  }, [isDesktop]);

  const toggle = useCallback(() => {
    if (isDesktop) setCollapsed((c) => !c);
    else setMobileOpen((o) => !o);
  }, [isDesktop]);

  // Ctrl/Cmd+B by default. Handlers that claim the shortcut first (e.g. the
  // editor's "bold") call preventDefault, so useShortcut leaves those alone.
  const shortcuts = useShortcuts();
  useShortcut(shortcuts.toggle_sidebar, (e) => {
    e.preventDefault();
    toggle();
  });

  // The tags shortcut shows the sidebar if it is hidden.
  const reveal = useCallback(() => {
    if (isDesktop) setCollapsed(false);
    else setMobileOpen(true);
  }, [isDesktop]);

  // Ctrl/Cmd+Alt+T by default: project tree ↔ tags (shown if hidden).
  useShortcut(shortcuts.tags, (e) => {
    e.preventDefault();
    toggleSidebarMode();
    reveal();
  });

  const value = useMemo(
    () => ({
      isDesktop,
      collapsed,
      mobileOpen,
      setMobileOpen,
      toggle,
      open: isDesktop ? !collapsed : mobileOpen,
    }),
    [isDesktop, collapsed, mobileOpen, toggle],
  );
  return <SidebarContext value={value}>{children}</SidebarContext>;
}

export function useSidebar(): SidebarContextValue {
  const ctx = useContext(SidebarContext);
  if (!ctx) throw new Error("useSidebar must be used inside <SidebarProvider>");
  return ctx;
}
