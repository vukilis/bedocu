// Pure helpers of the accent colour fields (Settings → Preferences, Workspace).
import { HEX_COLOR } from "@/features/theme/palettes";

/** "#ABCDEF", "abcdef", " #abcdef " → "#abcdef"; "" → ""; anything else → null. */
export function normalizeHex(input: string): string | null {
  const v = input.trim().toLowerCase();
  if (v === "") return "";
  const hex = v.startsWith("#") ? v : `#${v}`;
  return HEX_COLOR.test(hex) ? hex : null;
}

/** "4.52:1" (one decimal, floored so 4.49 never reads as 4.5). */
export function formatRatio(r: number): string {
  return `${(Math.floor(r * 10) / 10).toFixed(1)}:1`;
}
