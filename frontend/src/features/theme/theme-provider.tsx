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
import { useTabTitle } from "@/features/branding/branding";
import { useMyBranding } from "@/features/branding/my-branding";
import { useBranding } from "@/lib/api/branding";
import { usePreferences, useUpdatePreferences } from "@/lib/api/preferences";
import type { Branding, Preferences } from "@/lib/api/types";
import { useMediaQuery } from "@/lib/use-media-query";
import {
  type AppearanceSource,
  applyAppearance,
  applyBranding,
  type BrandingInfo,
  DEFAULT_BRAND_NAME,
  readCachedAppearance,
  toAppearance,
} from "./appearance";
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

/**
 * Applies the server's theme preference and the effective colour theme and
 * accents (preferences: user value, else the server default) whenever they
 * load or change, plus the user's branding (favicon, tab title). Render once,
 * logged in.
 */
export function ThemeSync() {
  const prefs = usePreferences().data;
  const serverTheme = prefs?.theme;
  const { setTheme } = useTheme();
  useEffect(() => {
    if (serverTheme) setTheme(serverTheme);
  }, [serverTheme, setTheme]);
  useAppearanceFrom(prefs, "user");
  const brand = useMyBranding();
  useBrandingSync(prefs ? { name: brand.name, logoUrl: brand.logoUrl } : undefined);
  useTabTitle(brand.name);
  return null;
}

/**
 * Logged-out pages (login) and the public share page: the default colour
 * theme and accents (GET /branding, no session) and the built-in favicon.
 * `keepPersonal` (login page): when this browser cached a user's own colours,
 * keep them (theme-init.js already applied them) instead of the defaults.
 */
export function PublicThemeSync({ keepPersonal = false }: { keepPersonal?: boolean }) {
  const branding = useBranding().data;
  const [personal] = useState(() => keepPersonal && readCachedAppearance().personal);
  useAppearanceFrom(personal ? undefined : branding, "default");
  useBrandingSync(branding ? { name: DEFAULT_BRAND_NAME, logoUrl: null } : undefined);
  return null;
}

function useAppearanceFrom(
  src:
    | Pick<Preferences | Branding, "color_theme" | "accent_color" | "accent_text_color">
    | undefined,
  source: AppearanceSource,
) {
  const palette = src?.color_theme;
  const accent = src?.accent_color;
  const accentText = src?.accent_text_color;
  const loaded = src !== undefined;
  useLayoutEffect(() => {
    if (!loaded) return; // keep what theme-init.js applied from the cache
    applyAppearance(
      toAppearance({ color_theme: palette, accent_color: accent, accent_text_color: accentText }),
      source,
    );
  }, [loaded, palette, accent, accentText, source]);
}

/** Sets the favicon and caches name and logo for theme-init.js (undefined = not loaded yet). */
function useBrandingSync(b: BrandingInfo | undefined) {
  const name = b?.name;
  const logoUrl = b?.logoUrl;
  useEffect(() => {
    if (name === undefined) return;
    applyBranding({ name, logoUrl: logoUrl ?? null });
  }, [name, logoUrl]);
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
