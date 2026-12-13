// Colour theme, accent colours and workspace branding on <html> (v4.0.0).
// public/theme-init.js applies the same cache before first paint: keep the
// key (APPEARANCE_KEY), the cache shape (CachedAppearance), the variable
// lists (ACCENT_VARS, ACCENT_TEXT_VARS) and the favicon logic in sync with it.
import type { ColorTheme } from "@/lib/api/types";
import { loadJSON, saveJSON } from "@/lib/storage";
import { HEX_COLOR, isColorTheme } from "./palettes";

/** localStorage key (after the "bedocu:" prefix). public/theme-init.js reads it too. */
export const APPEARANCE_KEY = "appearance";

/** The workspace name the server uses when none is set (config default). */
export const DEFAULT_WORKSPACE_NAME = "bedocu";

/** The built-in favicon (public/favicon.svg), used while there is no logo. */
export const DEFAULT_FAVICON = "/favicon.svg";

/** CSS variables an accent colour overrides. */
export const ACCENT_VARS = ["--primary", "--ring", "--sidebar-primary"] as const;
/** CSS variables an accent text colour overrides. */
export const ACCENT_TEXT_VARS = ["--primary-foreground", "--sidebar-primary-foreground"] as const;

export interface Appearance {
  palette: ColorTheme;
  /** "#rrggbb"; "" = the palette's own. */
  accent: string;
  /** "#rrggbb"; "" = the palette's own. */
  accentText: string;
}

export interface BrandingInfo {
  name: string;
  /** null = the built-in logo. */
  logoUrl: string | null;
}

export type CachedAppearance = Appearance & BrandingInfo;

const EMPTY: CachedAppearance = {
  palette: "neutral",
  accent: "",
  accentText: "",
  name: DEFAULT_WORKSPACE_NAME,
  logoUrl: null,
};

function hex(v: unknown): string {
  return typeof v === "string" && HEX_COLOR.test(v) ? v : "";
}

/** Normalizes anything (cache, a partial API answer) into a valid appearance. */
export function toAppearance(v: {
  color_theme?: unknown;
  accent_color?: unknown;
  accent_text_color?: unknown;
}): Appearance {
  return {
    palette: isColorTheme(v.color_theme) ? v.color_theme : "neutral",
    accent: hex(v.accent_color),
    accentText: hex(v.accent_text_color),
  };
}

/** What this browser last applied; defaults when nothing (valid) is cached. */
export function readCachedAppearance(): CachedAppearance {
  const v = loadJSON(APPEARANCE_KEY);
  if (typeof v !== "object" || v === null) return { ...EMPTY };
  const c = v as Partial<Record<keyof CachedAppearance, unknown>>;
  return {
    palette: isColorTheme(c.palette) ? c.palette : "neutral",
    accent: hex(c.accent),
    accentText: hex(c.accentText),
    name: typeof c.name === "string" && c.name.trim() ? c.name : DEFAULT_WORKSPACE_NAME,
    logoUrl: typeof c.logoUrl === "string" && c.logoUrl ? c.logoUrl : null,
  };
}

function updateCache(patch: Partial<CachedAppearance>): void {
  saveJSON(APPEARANCE_KEY, { ...readCachedAppearance(), ...patch });
}

/**
 * Sets the colour theme (`data-palette` on <html>, none for neutral) and the
 * accent overrides (inline custom properties; "" removes them), and caches
 * them for theme-init.js.
 */
export function applyAppearance(a: Appearance): void {
  const root = document.documentElement;
  const palette = isColorTheme(a.palette) ? a.palette : "neutral";
  if (palette === "neutral") root.removeAttribute("data-palette");
  else root.setAttribute("data-palette", palette);

  const accent = hex(a.accent);
  const accentText = hex(a.accentText);
  for (const name of ACCENT_VARS) {
    if (accent) root.style.setProperty(name, accent);
    else root.style.removeProperty(name);
  }
  for (const name of ACCENT_TEXT_VARS) {
    if (accentText) root.style.setProperty(name, accentText);
    else root.style.removeProperty(name);
  }
  updateCache({ palette, accent, accentText });
}

/** Sets the favicon to the workspace logo (or the built-in one) and caches the branding. */
export function applyBranding(b: BrandingInfo): void {
  const name = b.name.trim() || DEFAULT_WORKSPACE_NAME;
  const logoUrl = b.logoUrl || null;
  setFavicon(logoUrl);
  updateCache({ name, logoUrl });
}

function setFavicon(logoUrl: string | null): void {
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (!link) {
    link = document.createElement("link");
    link.rel = "icon";
    document.head.appendChild(link);
  }
  const href = logoUrl ?? DEFAULT_FAVICON;
  // The server re-encodes every logo as PNG.
  const type = logoUrl ? "image/png" : "image/svg+xml";
  if (link.getAttribute("href") !== href) link.setAttribute("href", href);
  if (link.getAttribute("type") !== type) link.setAttribute("type", type);
}

/** Browser tab title: "<page> · <workspace>", or just the workspace name. */
export function documentTitle(workspace: string, page?: string): string {
  const name = workspace.trim() || DEFAULT_WORKSPACE_NAME;
  return page ? `${page} · ${name}` : name;
}
