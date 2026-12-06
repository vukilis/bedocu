import type { Theme } from "@/lib/api/types";
import { loadJSON, saveJSON } from "@/lib/storage";

export type { Theme };
export type ResolvedTheme = "light" | "dark";

/** localStorage key (after the "bedocu:" prefix). public/theme-init.js reads it too. */
export const THEME_KEY = "theme";

export const THEMES: readonly Theme[] = ["light", "dark", "system"];

export function isTheme(v: unknown): v is Theme {
  return v === "light" || v === "dark" || v === "system";
}

/** The last theme this browser saw (server value or local choice); "system" if none. */
export function readCachedTheme(): Theme {
  const v = loadJSON(THEME_KEY);
  return isTheme(v) ? v : "system";
}

export function writeCachedTheme(theme: Theme): void {
  saveJSON(THEME_KEY, theme);
}

export function resolveTheme(theme: Theme, systemDark: boolean): ResolvedTheme {
  if (theme === "system") return systemDark ? "dark" : "light";
  return theme;
}

/** Toggles the `.dark` class on <html> that the Tailwind `dark:` variant keys off. */
export function applyTheme(resolved: ResolvedTheme): void {
  document.documentElement.classList.toggle("dark", resolved === "dark");
}
