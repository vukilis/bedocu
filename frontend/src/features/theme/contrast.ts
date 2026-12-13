// WCAG 2.x contrast for the accent colour check (v4.0.0).

/** Relative luminance of "#rrggbb"; NaN for anything else. */
export function luminance(hex: string): number {
  const m = /^#([0-9a-f]{6})$/i.exec(hex);
  if (!m) return Number.NaN;
  const n = Number.parseInt(m[1] ?? "", 16);
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin((n >> 16) & 255) + 0.7152 * lin((n >> 8) & 255) + 0.0722 * lin(n & 255);
}

/** Contrast ratio (1–21) between two "#rrggbb" colours; NaN if either is invalid. */
export function contrastRatio(a: string, b: string): number {
  const la = luminance(a);
  const lb = luminance(b);
  const [hi, lo] = la > lb ? [la, lb] : [lb, la];
  return (hi + 0.05) / (lo + 0.05);
}

/** Backgrounds the accent is checked against (close to the palettes' page backgrounds). */
export const LIGHT_BG = "#ffffff";
export const DARK_BG = "#0a0a0a";

/** Text on accent must reach this (blocks saving below it). */
export const MIN_TEXT_CONTRAST = 4.5;
/** Accent against a page background should reach this (warning only). */
export const MIN_UI_CONTRAST = 3;

export interface AccentCheck {
  text: number;
  light: number;
  dark: number;
  /** Text contrast below MIN_TEXT_CONTRAST. */
  blocking: boolean;
  /** Which backgrounds fall below MIN_UI_CONTRAST. */
  warnings: ("light" | "dark")[];
}

/** Checks an accent / accent text pair; null when either is empty or invalid. */
export function checkAccent(accent: string, text: string): AccentCheck | null {
  const t = contrastRatio(accent, text);
  if (Number.isNaN(t)) return null;
  const light = contrastRatio(accent, LIGHT_BG);
  const dark = contrastRatio(accent, DARK_BG);
  const warnings: ("light" | "dark")[] = [];
  if (light < MIN_UI_CONTRAST) warnings.push("light");
  if (dark < MIN_UI_CONTRAST) warnings.push("dark");
  return { text: t, light, dark, blocking: t < MIN_TEXT_CONTRAST, warnings };
}
