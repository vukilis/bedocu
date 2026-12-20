// Calendar (v7.0.0): notes per day and the notes of a day or range.
import {
  infiniteQueryOptions,
  queryOptions,
  useInfiniteQuery,
  useQuery,
} from "@tanstack/react-query";
import { type DayRange, rangeToMs } from "@/lib/calendar";
import { api } from "./client";
import { queryKeys } from "./keys";
import { useUnreadNotifications } from "./refs";
import type { NotificationPage, Page, RecentDocument, UserRef } from "./types";

/**
 * Which timestamp places a note on a day; any = created or last modified;
 * modified = last modified after it was created.
 */
export type CalendarField = "created" | "updated" | "modified" | "any";

/** GET /api/v1/documents/recent row; created_at/created_by come with every row. */
export interface CalendarDocument extends RecentDocument {
  created_at: number;
  /** null = deleted user. */
  created_by: UserRef | null;
}

/** GET /api/v1/documents/calendar answer: only days with notes. */
export interface CalendarDays {
  days: Record<string, number>;
}

export interface CalendarFilter {
  range: DayRange;
  field: CalendarField;
  /** 0 = every project. */
  projectId: number;
}

/** The browser's IANA zone, so the server buckets days like the grid. */
export function timeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/** Query string shared by both endpoints (exported for tests). */
export function calendarQuery(f: CalendarFilter, extra?: Record<string, string>): string {
  const { from, to } = rangeToMs(f.range);
  const qs = new URLSearchParams({ from: String(from), to: String(to), field: f.field });
  if (f.projectId > 0) qs.set("project_id", String(f.projectId));
  for (const [k, v] of Object.entries(extra ?? {})) qs.set(k, v);
  return qs.toString();
}

export function calendarDaysQueryOptions(f: CalendarFilter) {
  return queryOptions({
    queryKey: queryKeys.calendarDays(f),
    queryFn: ({ signal }) =>
      api
        .get<CalendarDays>(`documents/calendar?${calendarQuery(f, { tz: timeZone() })}`, {
          signal,
        })
        .then((r) => r.days ?? {}),
    staleTime: 30_000,
  });
}

/** Notes per day ("YYYY-MM-DD" → count) in a range of at most 62 days. */
export function useCalendarDays(f: CalendarFilter, opts?: { enabled?: boolean }) {
  return useQuery({
    ...calendarDaysQueryOptions(f),
    enabled: opts?.enabled ?? true,
    placeholderData: (prev) => prev,
  });
}

/** Notes created (or updated) in the range, newest first. */
export function useCalendarDocuments(f: CalendarFilter, opts?: { enabled?: boolean }) {
  return useInfiniteQuery({
    ...infiniteQueryOptions({
      queryKey: queryKeys.calendarDocuments(f),
      queryFn: ({ pageParam, signal }) => {
        const extra: Record<string, string> = { limit: "50" };
        if (pageParam) extra.cursor = pageParam;
        return api.get<Page<CalendarDocument>>(`documents/recent?${calendarQuery(f, extra)}`, {
          signal,
        });
      },
      initialPageParam: null as string | null,
      getNextPageParam: (last) => last.next_cursor,
      staleTime: 30_000,
    }),
    enabled: opts?.enabled ?? true,
  });
}

/**
 * Unread notifications per day ("YYYY-MM-DD" → count, by when they arrived)
 * in a range of at most 62 days. Keyed under the notifications prefix, so
 * reading one (the bell, opening the note) refreshes it, and by the bell's
 * unread count, so a new notification does too.
 */
export function useUnreadNotificationDays(range: DayRange): Record<string, number> | undefined {
  const unread = useUnreadNotifications().data?.unread ?? 0;
  const q = useQuery({
    queryKey: queryKeys.notificationDays(range, unread),
    queryFn: ({ signal }) => {
      const { from, to } = rangeToMs(range);
      const qs = new URLSearchParams({ from: String(from), to: String(to), tz: timeZone() });
      return api
        .get<CalendarDays>(`me/notifications/calendar?${qs}`, { signal })
        .then((r) => r.days ?? {});
    },
    // Nothing unread: no request, no marks.
    enabled: unread > 0,
    placeholderData: (prev) => prev,
    staleTime: 30_000,
  });
  // A disabled query would still show the placeholder (the last marks).
  return unread > 0 ? q.data : undefined;
}

/**
 * Notifications (read or not) that arrived in the calendar's day or range,
 * newest first. Under the notifications prefix, so reading one refreshes it.
 */
export function useNotificationsInRange(range: DayRange) {
  return useInfiniteQuery({
    queryKey: queryKeys.notificationsInRange(range),
    queryFn: ({ pageParam, signal }) => {
      const { from, to } = rangeToMs(range);
      const qs = new URLSearchParams({ from: String(from), to: String(to), limit: "20" });
      if (pageParam) qs.set("cursor", pageParam);
      return api.get<NotificationPage>(`me/notifications?${qs}`, { signal });
    },
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    staleTime: 30_000,
  });
}

/** GET /api/v1/documents/calendar/summary answer (Go: httpapi.CalendarSummary). */
export interface CalendarSummary {
  /** Notes created in the range. */
  created: number;
  /** Notes last modified in the range after they were created. */
  modified: number;
  /** My unread notifications that arrived in the range. */
  unread: number;
  /** Most active projects, most notes first (at most 5). */
  projects: { id: number; name: string; count: number }[];
  /** Who created or modified the most notes (at most 6). */
  people: { id: number; username: string; count: number }[];
}

/** The calendar's overview of a day or range (at most 366 days). */
export function useCalendarSummary(range: DayRange, projectId: number) {
  // The bell's count in the key: reading a notification refreshes the tile.
  const unread = useUnreadNotifications().data?.unread ?? 0;
  return useQuery({
    queryKey: queryKeys.calendarSummary({ range, projectId }, unread),
    queryFn: ({ signal }) => {
      const { from, to } = rangeToMs(range);
      const qs = new URLSearchParams({ from: String(from), to: String(to) });
      if (projectId > 0) qs.set("project_id", String(projectId));
      return api.get<CalendarSummary>(`documents/calendar/summary?${qs}`, { signal });
    },
    placeholderData: (prev) => prev,
    staleTime: 30_000,
  });
}
