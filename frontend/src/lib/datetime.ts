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
