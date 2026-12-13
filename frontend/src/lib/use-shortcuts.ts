import { useEffect, useMemo, useRef } from "react";
import { usePreferences } from "./api/preferences";
import { matchesCombo, resolveShortcuts, type ShortcutMap } from "./shortcuts";

/** The current user's effective shortcuts (defaults until preferences load). */
export function useShortcuts(): ShortcutMap {
  const overrides = usePreferences().data?.shortcuts;
  return useMemo(() => resolveShortcuts(overrides), [overrides]);
}

/** Options of useShortcut. */
export interface UseShortcutOptions {
  enabled?: boolean;
  /** Fire on auto-repeat too (default false). */
  repeat?: boolean;
  /** Skip the event when something else on the page already handled it (default true). */
  skipHandled?: boolean;
}

/**
 * Calls the latest `run` when the window sees `combo` ("" = never). Events
 * another handler already prevented (e.g. Monaco's own keybinding) are
 * skipped, so one key press runs one action.
 */
export function useShortcut(
  combo: string,
  run: (e: KeyboardEvent) => void,
  { enabled = true, repeat = false, skipHandled = true }: UseShortcutOptions = {},
) {
  const ref = useRef(run);
  ref.current = run;
  useEffect(() => {
    if (!enabled || combo === "") return;
    function onKey(e: KeyboardEvent) {
      if ((skipHandled && e.defaultPrevented) || (!repeat && e.repeat)) return;
      if (!matchesCombo(e, combo)) return;
      ref.current(e);
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [combo, enabled, repeat, skipHandled]);
}
