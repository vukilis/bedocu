import type { Preferences } from "./api/types";

export type DateTimePrefs = Pick<Preferences, "date_format" | "time_format">;

const pad = (n: number) => String(n).padStart(2, "0");

/** Formats a date with a preference pattern: DD.MM.YYYY | YYYY-MM-DD | MM/DD/YYYY (local time). */
export function formatDate(ms: number, format: string): string {
  const d = new Date(ms);
  const parts: Record<string, string> = {
    DD: pad(d.getDate()),
    MM: pad(d.getMonth() + 1),
    YYYY: String(d.getFullYear()),
  };
  return format.replace(/YYYY|DD|MM/g, (t) => parts[t] ?? t);
}

/** Formats the local time as 24h ("14:05") or 12h ("2:05 PM"). */
export function formatTime(ms: number, timeFormat: string): string {
  const d = new Date(ms);
  const h = d.getHours();
  const m = pad(d.getMinutes());
  if (timeFormat === "12h") return `${h % 12 || 12}:${m} ${h < 12 ? "AM" : "PM"}`;
  return `${pad(h)}:${m}`;
}

/** Date and time per the user's preferences; falls back to DD.MM.YYYY 24h while they load. */
export function formatDateTime(ms: number, prefs?: DateTimePrefs): string {
  const p = prefs ?? { date_format: "DD.MM.YYYY", time_format: "24h" };
  return `${formatDate(ms, p.date_format)} ${formatTime(ms, p.time_format)}`;
}

const relUnits: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 24 * 3600_000],
  ["month", 30 * 24 * 3600_000],
  ["week", 7 * 24 * 3600_000],
  ["day", 24 * 3600_000],
  ["hour", 3600_000],
  ["minute", 60_000],
];

let rtf: Intl.RelativeTimeFormat | undefined;

/** "just now", "5 minutes ago", "yesterday", "in 3 days" (English, like the rest of the UI). */
export function formatRelative(ms: number, now = Date.now()): string {
  const diff = ms - now;
  if (Math.abs(diff) < 60_000) return "just now";
  rtf ??= new Intl.RelativeTimeFormat("en", { numeric: "auto" });
  for (const [unit, size] of relUnits) {
    if (Math.abs(diff) >= size) return rtf.format(Math.trunc(diff / size), unit);
  }
  return rtf.format(Math.trunc(diff / 60_000), "minute");
}

/** "YYYY-MM-DD" (an <input type="date"> value) → unix ms at local 00:00 or 23:59:59.999; undefined if empty/invalid. */
export function dateInputToMs(value: string, endOfDay = false): number | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!m) return undefined;
  const d = endOfDay
    ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 23, 59, 59, 999)
    : new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  return Number.isNaN(d.getTime()) ? undefined : d.getTime();
}
