// /calendar search params: ?date=2026-12-03 or ?from=2026-12-01&to=2026-12-07,
// &month=2026-12 (when the grid shows another month than the selection's),
// &project=<id>, &show=created|modified (the overview's filter of the note
// list). Pure, so the route stays tiny.
import {
  type DayRange,
  isDayKey,
  isMonthKey,
  type MonthKey,
  monthOf,
  normalizeRange,
  todayKey,
} from "@/lib/calendar";

export interface CalendarSearch {
  date?: string;
  from?: string;
  to?: string;
  month?: string;
  show?: "created" | "modified";
  project?: number;
}

export function parseCalendarSearch(search: Record<string, unknown>): CalendarSearch {
  const out: CalendarSearch = {};
  if (isDayKey(search.from) && isDayKey(search.to)) {
    const r = normalizeRange(search.from, search.to);
    if (r.from === r.to) out.date = r.from;
    else {
      out.from = r.from;
      out.to = r.to;
    }
  } else if (isDayKey(search.date)) out.date = search.date;
  if (isMonthKey(search.month)) out.month = search.month;
  if (search.show === "created" || search.show === "modified") out.show = search.show;
  const project = Number(search.project);
  if (Number.isInteger(project) && project > 0) out.project = project;
  return out;
}

/** The selected days; today when nothing is selected. */
export function selectionOf(s: CalendarSearch, now = Date.now()): DayRange {
  if (s.from && s.to) return { from: s.from, to: s.to };
  const d = s.date ?? todayKey(now);
  return { from: d, to: d };
}

export function monthShown(s: CalendarSearch, now = Date.now()): MonthKey {
  return s.month ?? monthOf(selectionOf(s, now).from);
}

/** Search params for a new selection, keeping the project. */
export function withSelection(s: CalendarSearch, r: DayRange, month: MonthKey): CalendarSearch {
  const { date: _d, from: _f, to: _t, month: _m, ...rest } = s;
  const next: CalendarSearch =
    r.from === r.to ? { ...rest, date: r.from } : { ...rest, from: r.from, to: r.to };
  if (month !== monthOf(r.from)) next.month = month;
  return next;
}

/** Search params for another month in the grid. */
export function withMonth(s: CalendarSearch, month: MonthKey, now = Date.now()): CalendarSearch {
  const { month: _m, ...rest } = s;
  return month === monthOf(selectionOf(s, now).from) ? rest : { ...rest, month };
}
