import type { AdminActivityDay, AdminWarningCode } from "@/lib/api/types";

// Pure helpers of the dashboard's activity chart and warnings (v6.0.0).

export type ActivityKey = "sign_ins" | "created" | "edited";

/** The chart's series, one small chart each. */
export const ACTIVITY_SERIES: readonly { key: ActivityKey; label: string; unit: string }[] = [
  { key: "sign_ins", label: "Sign-ins", unit: "sign-ins" },
  { key: "created", label: "Notes created", unit: "notes created" },
  { key: "edited", label: "Notes edited", unit: "notes edited" },
];

export const ACTIVITY_RANGES = [7, 30] as const;
export type ActivityRange = (typeof ACTIVITY_RANGES)[number];

/** The last n days (the answer is oldest first, today last). */
export function lastDays(days: readonly AdminActivityDay[], n: number): AdminActivityDay[] {
  return days.slice(Math.max(0, days.length - n));
}

export function total(days: readonly AdminActivityDay[], key: ActivityKey): number {
  return days.reduce((s, d) => s + d[key], 0);
}

/** The top of the scale: the smallest 1, 2 or 5 × 10^k at or above max (at least 1). */
export function niceMax(max: number): number {
  if (!(max > 1)) return 1;
  const exp = 10 ** Math.floor(Math.log10(max));
  for (const m of [1, 2, 5, 10]) {
    if (m * exp >= max) return m * exp;
  }
  return 10 * exp;
}

export interface Bar {
  /** Left edge and width of the day's slot (the hover target). */
  x: number;
  w: number;
  /** Top of the bar and its height (0 for an empty day). */
  y: number;
  h: number;
}

/**
 * Lays out one bar per value in a width × height box: equal slots with gap
 * between them, heights scaled to top (niceMax of the values).
 */
export function layoutBars(
  values: readonly number[],
  width: number,
  height: number,
  gap = 2,
): Bar[] {
  const n = values.length;
  if (n === 0) return [];
  const top = niceMax(Math.max(...values));
  const w = Math.max(0, (width - gap * (n - 1)) / n);
  return values.map((v, i) => {
    const h = (Math.max(0, v) / top) * height;
    return { x: i * (w + gap), w, y: height - h, h };
  });
}

/** An SVG path of a bar whose top corners are rounded (radius r, clipped to fit). */
export function barPath({ x, y, w, h }: Bar, r = 4): string {
  if (h <= 0 || w <= 0) return "";
  const rr = Math.min(r, w / 2, h);
  const b = y + h;
  const f = (n: number) => Number(n.toFixed(2));
  return [
    `M${f(x)},${f(b)}`,
    `V${f(y + rr)}`,
    `Q${f(x)},${f(y)} ${f(x + rr)},${f(y)}`,
    `H${f(x + w - rr)}`,
    `Q${f(x + w)},${f(y)} ${f(x + w)},${f(y + rr)}`,
    `V${f(b)}`,
    "Z",
  ].join(" ");
}

const dayFormat = new Intl.DateTimeFormat(undefined, {
  month: "short",
  day: "numeric",
  timeZone: "UTC",
});

/** "2026-12-18" → "Dec 18" (the day is a UTC day). */
export function formatDay(day: string): string {
  const t = Date.parse(`${day}T00:00:00Z`);
  return Number.isNaN(t) ? day : dayFormat.format(t);
}

/** Where a dashboard warning is fixed: an Admin tab, if any. */
export const WARNING_TABS: Record<
  AdminWarningCode,
  "authentication" | "blacklist" | "users" | "applications" | null
> = {
  sso_provider_error: "authentication",
  secret_key_missing: "authentication",
  mail_unavailable: "authentication",
  blacklist_flags_open: "blacklist",
  single_admin: "users",
  documents_missing: null,
  webhook_events_dropped: "applications",
};
