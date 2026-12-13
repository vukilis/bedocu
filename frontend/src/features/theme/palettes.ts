// Colour themes (v4.0.0): each is a set of CSS variables in index.css
// ([data-palette=...] and .dark[data-palette=...]). Keep in sync with
// config.ColorThemes in Go and public/theme-init.js.
import type { ColorTheme } from "@/lib/api/types";

export const COLOR_THEMES: readonly { value: ColorTheme; label: string; swatch: string }[] = [
  { value: "neutral", label: "Neutral", swatch: "#262626" },
  { value: "slate", label: "Slate", swatch: "#334155" },
  { value: "ocean", label: "Ocean", swatch: "#0369a1" },
  { value: "forest", label: "Forest", swatch: "#15803d" },
  { value: "rose", label: "Rose", swatch: "#be123c" },
  { value: "amber", label: "Amber", swatch: "#b45309" },
  { value: "violet", label: "Violet", swatch: "#6d28d9" },
];

export function isColorTheme(v: unknown): v is ColorTheme {
  return COLOR_THEMES.some((t) => t.value === v);
}

/** "#rrggbb" (lowercase), as the server accepts it. */
export const HEX_COLOR = /^#[0-9a-f]{6}$/;
