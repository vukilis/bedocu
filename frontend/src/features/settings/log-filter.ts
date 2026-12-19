import type { LogCategory, LogFilter, LogLevel } from "@/lib/api/types";
import { dateInputToMs } from "@/lib/datetime";

/** "Any" value of every log filter select. */
export const ALL = "all";

/**
 * The log filter controls' state (Settings → Logs and Admin → Logs). Dates
 * are `<input type="date">` values; action is "category/action" or ALL; user
 * is a user id or ALL (Admin → Logs only).
 */
export interface LogFilterState {
  from: string;
  to: string;
  level: LogLevel | typeof ALL;
  category: LogCategory | typeof ALL;
  action: string;
  user: string;
}

export const EMPTY_LOG_FILTER: LogFilterState = {
  from: "",
  to: "",
  level: ALL,
  category: ALL,
  action: ALL,
  user: ALL,
};

/** "From" is after "To": the list is not loaded. */
export function logRangeInvalid(s: LogFilterState): boolean {
  return s.from !== "" && s.to !== "" && s.from > s.to;
}

/** Whether any filter differs from EMPTY_LOG_FILTER. */
export function isLogFiltered(s: LogFilterState): boolean {
  return (Object.keys(EMPTY_LOG_FILTER) as (keyof LogFilterState)[]).some(
    (k) => s[k] !== EMPTY_LOG_FILTER[k],
  );
}

/**
 * The API filter of the controls. Dates are local days (From at 00:00, To at
 * 23:59:59.999); an action carries its own category.
 */
export function toLogFilter(s: LogFilterState): LogFilter {
  const f: LogFilter = {};
  const fromMs = dateInputToMs(s.from);
  const toMs = dateInputToMs(s.to, true);
  if (fromMs !== undefined) f.from = fromMs;
  if (toMs !== undefined) f.to = toMs;
  if (s.level !== ALL) f.level = s.level;
  if (s.category !== ALL) f.category = s.category;
  if (s.action !== ALL) {
    const [cat, action] = s.action.split("/");
    if (cat && action) {
      f.category = cat as LogCategory;
      f.action = action;
    }
  }
  const uid = Number(s.user);
  if (s.user !== ALL && Number.isInteger(uid) && uid > 0) f.user_id = uid;
  return f;
}

/**
 * Applies a change of one control: picking an action also picks its area,
 * and switching to another area drops an action of a different one.
 */
export function updateLogFilter(s: LogFilterState, patch: Partial<LogFilterState>): LogFilterState {
  const next = { ...s, ...patch };
  if (patch.action !== undefined && patch.action !== ALL) {
    next.category = patch.action.split("/")[0] as LogCategory;
  }
  if (
    patch.category !== undefined &&
    next.action !== ALL &&
    (patch.category === ALL || !next.action.startsWith(`${patch.category}/`))
  ) {
    next.action = ALL;
  }
  return next;
}
