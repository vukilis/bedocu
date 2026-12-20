// The sidebar's small month calendar: dots on days with notes created or
// modified, red dots on days with unread notifications; a click opens
// /calendar on that day, shift-click or a drag on that range. Lazy-loaded by
// the sidebar's Calendar section.
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useState } from "react";
import { useCalendarDays, useUnreadNotificationDays } from "@/lib/api/calendar";
import { usePreferences } from "@/lib/api/preferences";
import { type MonthKey, monthGridRange, monthOf, todayKey } from "@/lib/calendar";
import { MonthGrid } from "./MonthGrid";
import { parseCalendarSearch, selectionOf } from "./search";

export function MiniCalendar() {
  const prefs = usePreferences().data;
  const weekStart = prefs?.first_day_of_week ?? "monday";
  const navigate = useNavigate();
  // Mirror the calendar page's selection while it is open.
  const pageSelection = useRouterState({
    select: (s) =>
      s.location.pathname.replace(/\/+$/, "") === "/calendar"
        ? selectionOf(parseCalendarSearch(s.location.search as Record<string, unknown>))
        : null,
    structuralSharing: true,
  });
  const [month, setMonth] = useState<MonthKey>(() => monthOf(todayKey()));
  const range = monthGridRange(month, weekStart);
  const unread = useUnreadNotificationDays(range);
  const counts = useCalendarDays({
    range,
    field: "any",
    projectId: 0,
  });

  return (
    <div className="px-1 pt-1">
      <MonthGrid
        label="Mini calendar"
        month={month}
        onMonthChange={setMonth}
        weekStart={weekStart}
        selected={pageSelection}
        counts={counts.data}
        unread={unread}
        range
        onSelect={(r, how) =>
          void navigate({
            to: "/calendar",
            search: r.from === r.to ? { date: r.from } : { from: r.from, to: r.to },
            // A drag or shift-click refines one selection: one history entry.
            replace: how !== "click",
          })
        }
      />
    </div>
  );
}
