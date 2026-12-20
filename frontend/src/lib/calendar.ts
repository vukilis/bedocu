// Pure calendar helpers: day keys ("YYYY-MM-DD", like an <input type="date">
// value), month grids that honour the first_day_of_week preference, ranges
// of days and their local-midnight bounds. Every date is built with the
// local Date constructor, so DST days (23 or 25 hours) come out right.

export type WeekStart = "monday" | "sunday";

/** A local calendar day as "YYYY-MM-DD". */
export type DayKey = string;

/** An inclusive range of days; from <= to. */
export interface DayRange {
  from: DayKey;
  to: DayKey;
}

const pad = (n: number) => String(n).padStart(2, "0");
const DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;
const MONTH_RE = /^(\d{4})-(\d{2})$/;

/** The local day of a Date or unix ms. */
export function dayKey(d: Date | number): DayKey {
  const date = typeof d === "number" ? new Date(d) : d;
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Today's local day. */
export function todayKey(now = Date.now()): DayKey {
  return dayKey(now);
}

/** "YYYY-MM-DD" → [year, monthIndex 0-11, day]; undefined when invalid (e.g. 2026-02-30). */
export function parseDayKey(key: unknown): [number, number, number] | undefined {
  if (typeof key !== "string") return undefined;
  const m = DAY_RE.exec(key);
  if (!m) return undefined;
  const y = Number(m[1]);
  const mo = Number(m[2]) - 1;
  const d = Number(m[3]);
  const date = new Date(y, mo, d);
  if (date.getFullYear() !== y || date.getMonth() !== mo || date.getDate() !== d) return undefined;
  return [y, mo, d];
}

export function isDayKey(key: unknown): key is DayKey {
  return parseDayKey(key) !== undefined;
}

/** Local midnight at the start of the day, unix ms. */
export function dayStartMs(key: DayKey): number {
  const p = parseDayKey(key);
  if (!p) return Number.NaN;
  return new Date(p[0], p[1], p[2]).getTime();
}

/** The day n days after (n < 0: before) key. */
export function addDays(key: DayKey, n: number): DayKey {
  const p = parseDayKey(key);
  if (!p) return key;
  return dayKey(new Date(p[0], p[1], p[2] + n));
}

/** The same day of the month n months later, clamped to the month's last day. */
export function addMonths(key: DayKey, n: number): DayKey {
  const p = parseDayKey(key);
  if (!p) return key;
  const last = new Date(p[0], p[1] + n + 1, 0).getDate();
  return dayKey(new Date(p[0], p[1] + n, Math.min(p[2], last)));
}

/** Day keys sort as strings. */
export function compareDays(a: DayKey, b: DayKey): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

/** The two ends in order. */
export function normalizeRange(a: DayKey, b: DayKey): DayRange {
  return compareDays(a, b) <= 0 ? { from: a, to: b } : { from: b, to: a };
}

export function inRange(key: DayKey, r: DayRange | null | undefined): boolean {
  return !!r && key >= r.from && key <= r.to;
}

/** Number of days in the inclusive range. */
export function rangeLength(r: DayRange): number {
  const p = parseDayKey(r.from);
  const q = parseDayKey(r.to);
  if (!p || !q) return 0;
  // UTC dates: no DST in the difference.
  return Math.round((Date.UTC(q[0], q[1], q[2]) - Date.UTC(p[0], p[1], p[2])) / 86_400_000) + 1;
}

/** [from, to) in unix ms: local midnight of the first day to local midnight after the last. */
export function rangeToMs(r: DayRange): { from: number; to: number } {
  return { from: dayStartMs(r.from), to: dayStartMs(addDays(r.to, 1)) };
}

/** A month as "YYYY-MM". */
export type MonthKey = string;

export function monthOf(key: DayKey): MonthKey {
  return key.slice(0, 7);
}

export function isMonthKey(key: unknown): key is MonthKey {
  if (typeof key !== "string") return false;
  const m = MONTH_RE.exec(key);
  return !!m && Number(m[2]) >= 1 && Number(m[2]) <= 12;
}

export function addMonthsToMonth(month: MonthKey, n: number): MonthKey {
  return monthOf(addMonths(`${month}-01`, n));
}

/** Index 0-6 of the weekday column (0 = the first day of the week). */
export function weekdayColumn(date: Date, weekStart: WeekStart): number {
  const dow = date.getDay(); // 0 = Sunday
  return weekStart === "monday" ? (dow + 6) % 7 : dow;
}

/** The 42 days (6 weeks) shown for a month, starting on the first day of the week. */
export function monthGrid(month: MonthKey, weekStart: WeekStart): DayKey[] {
  const m = MONTH_RE.exec(month);
  const y = Number(m?.[1] ?? 1970);
  const mo = Number(m?.[2] ?? 1) - 1;
  const first = new Date(y, mo, 1);
  const offset = weekdayColumn(first, weekStart);
  const out: DayKey[] = [];
  for (let i = 0; i < 42; i++) out.push(dayKey(new Date(y, mo, 1 - offset + i)));
  return out;
}

/** The first and last day of the grid. */
export function monthGridRange(month: MonthKey, weekStart: WeekStart): DayRange {
  const days = monthGrid(month, weekStart);
  return { from: days[0] as DayKey, to: days[41] as DayKey };
}

const SHORT = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const LONG = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const MONTHS = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
];

/** Column headers in order: short and long weekday names. */
export function weekdayNames(weekStart: WeekStart): { short: string; long: string }[] {
  const start = weekStart === "monday" ? 1 : 0;
  return Array.from({ length: 7 }, (_, i) => {
    const d = (start + i) % 7;
    return { short: SHORT[d] as string, long: LONG[d] as string };
  });
}

/** "December 2026". */
export function monthLabel(month: MonthKey): string {
  const [y, m] = month.split("-");
  return `${MONTHS[Number(m) - 1] ?? ""} ${y}`;
}

/** "Thursday, 3 December 2026" for screen readers. */
export function dayLabel(key: DayKey): string {
  const p = parseDayKey(key);
  if (!p) return key;
  const d = new Date(p[0], p[1], p[2]);
  return `${LONG[d.getDay()]}, ${p[2]} ${MONTHS[p[1]]} ${p[0]}`;
}

/** The day a keyboard key moves focus to, or undefined for other keys. */
export function moveFocus(
  key: DayKey,
  keyName: string,
  weekStart: WeekStart,
  ctrlOrMeta = false,
): DayKey | undefined {
  switch (keyName) {
    case "ArrowLeft":
      return addDays(key, -1);
    case "ArrowRight":
      return addDays(key, 1);
    case "ArrowUp":
      return addDays(key, -7);
    case "ArrowDown":
      return addDays(key, 7);
    case "PageUp":
      return ctrlOrMeta ? addMonths(key, -12) : addMonths(key, -1);
    case "PageDown":
      return ctrlOrMeta ? addMonths(key, 12) : addMonths(key, 1);
    case "Home": {
      const p = parseDayKey(key);
      if (!p) return key;
      return addDays(key, -weekdayColumn(new Date(p[0], p[1], p[2]), weekStart));
    }
    case "End": {
      const p = parseDayKey(key);
      if (!p) return key;
      return addDays(key, 6 - weekdayColumn(new Date(p[0], p[1], p[2]), weekStart));
    }
    default:
      return undefined;
  }
}
