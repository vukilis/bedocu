import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import { loadJSON, saveJSON } from "@/lib/storage";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";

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

/** True for Ctrl+B (Cmd+B on macOS) without other modifiers. */
export function isToggleShortcut(
  e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">,
): boolean {
  return (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "b";
}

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

  // Ctrl/Cmd+B. Handlers that claim the shortcut first (e.g. the editor's
  // "bold") call preventDefault, so we leave those alone.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.repeat || !isToggleShortcut(e)) return;
      e.preventDefault();
      toggle();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [toggle]);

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
