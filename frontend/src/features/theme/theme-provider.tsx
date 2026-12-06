import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
} from "react";
import { usePreferences, useUpdatePreferences } from "@/lib/api/preferences";
import { useMediaQuery } from "@/lib/use-media-query";
import {
  applyTheme,
  type ResolvedTheme,
  readCachedTheme,
  resolveTheme,
  type Theme,
  writeCachedTheme,
} from "./theme";

interface ThemeContextValue {
  /** The chosen theme (may be "system"). */
  theme: Theme;
  /** What is actually shown. */
  resolvedTheme: ResolvedTheme;
  /** Applies and caches a theme locally (no server call; see useThemePreference). */
  setTheme: (theme: Theme) => void;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

/**
 * Owns the `.dark` class on <html>. Starts from the localStorage cache (the
 * same value public/theme-init.js applied before first paint), follows
 * prefers-color-scheme live in "system" mode. The server preference is the
 * source of truth: <ThemeSync/> (inside the logged-in layout) pushes it in.
 */
export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(readCachedTheme);
  const systemDark = useMediaQuery("(prefers-color-scheme: dark)");
  const resolvedTheme = resolveTheme(theme, systemDark);

  useLayoutEffect(() => applyTheme(resolvedTheme), [resolvedTheme]);

  const setTheme = useCallback((t: Theme) => {
    writeCachedTheme(t);
    setThemeState(t);
  }, []);

  const value = useMemo(
    () => ({ theme, resolvedTheme, setTheme }),
    [theme, resolvedTheme, setTheme],
  );
  return <ThemeContext value={value}>{children}</ThemeContext>;
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used inside <ThemeProvider>");
  return ctx;
}

/** Applies the server's theme preference whenever it loads or changes. Render once, logged in. */
export function ThemeSync() {
  const serverTheme = usePreferences().data?.theme;
  const { setTheme } = useTheme();
  useEffect(() => {
    if (serverTheme) setTheme(serverTheme);
  }, [serverTheme, setTheme]);
  return null;
}

/**
 * The theme plus a setter that applies immediately and saves to the server.
 * On failure the server value is restored.
 */
export function useThemePreference(opts?: { onError?: (error: unknown) => void }) {
  const { theme, resolvedTheme, setTheme } = useTheme();
  const prefs = usePreferences();
  const update = useUpdatePreferences();
  const onError = opts?.onError;

  const save = useCallback(
    (t: Theme) => {
      const previous = prefs.data?.theme;
      setTheme(t);
      update.mutate(
        { theme: t },
        {
          onError: (err) => {
            if (previous) setTheme(previous);
            onError?.(err);
          },
        },
      );
    },
    [prefs.data?.theme, setTheme, update.mutate, onError],
  );
  return { theme, resolvedTheme, setTheme: save };
}
