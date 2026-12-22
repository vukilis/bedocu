import { lazy, Suspense, useEffect, useState } from "react";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";

const ShortcutsDialog = lazy(() => import("./ShortcutsDialog"));

const OPEN_EVENT = "bedocu:shortcuts-help";

/** Opens the keyboard shortcuts dialog (the host must be mounted). */
export function openShortcutsHelp() {
  window.dispatchEvent(new Event(OPEN_EVENT));
}

/**
 * Owns the keyboard shortcuts dialog: opened by its shortcut (Mod+/ by
 * default) or openShortcutsHelp(). The dialog chunk loads on first open.
 */
export function ShortcutsHelpHost() {
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const shortcuts = useShortcuts();

  const show = () => {
    setLoaded(true);
    setOpen(true);
  };
  useShortcut(shortcuts.shortcuts_help, (e) => {
    e.preventDefault();
    if (open) setOpen(false);
    else show();
  });
  useEffect(() => {
    const on = () => {
      setLoaded(true);
      setOpen(true);
    };
    window.addEventListener(OPEN_EVENT, on);
    return () => window.removeEventListener(OPEN_EVENT, on);
  }, []);

  if (!loaded) return null;
  return (
    <Suspense fallback={null}>
      <ShortcutsDialog open={open} onOpenChange={setOpen} />
    </Suspense>
  );
}
