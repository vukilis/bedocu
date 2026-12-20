// /calendar: the month grid on top (notes created or modified per day,
// unread notifications marked); below it, for the selected day or range,
// the notes on the left and the notifications on the right (AGENTS.md
// v7.0.0 Calendar).
import { Link } from "@tanstack/react-router";
import { useMemo } from "react";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { docTypeInfo } from "@/features/documents/doc-types";
import { documentLink } from "@/features/documents/links";
import { PageTitle } from "@/features/topnav/slot";
import {
  type CalendarDocument,
  useCalendarDays,
  useCalendarDocuments,
  useUnreadNotificationDays,
} from "@/lib/api/calendar";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects } from "@/lib/api/projects";
import type { Preferences } from "@/lib/api/types";
import {
  type DayRange,
  dayLabel,
  dayStartMs,
  monthGridRange,
  monthOf,
  rangeToMs,
  todayKey,
} from "@/lib/calendar";
import { formatDate, formatDateTime, formatTime } from "@/lib/datetime";
import { locationLabel } from "@/lib/location-label";
import { CalendarNotifications } from "./CalendarNotifications";
import { CalendarSummary } from "./CalendarSummary";
import { MonthGrid } from "./MonthGrid";
import { type CalendarSearch, monthShown, selectionOf, withMonth, withSelection } from "./search";

export function CalendarPage({
  search,
  onSearch,
}: {
  search: CalendarSearch;
  onSearch: (s: CalendarSearch, replace: boolean) => void;
}) {
  const prefs = usePreferences().data;
  const weekStart = prefs?.first_day_of_week ?? "monday";
  const projects = useProjects();
  const selection = selectionOf(search);
  const month = monthShown(search);
  const projectId = search.project ?? 0;

  const gridRange = monthGridRange(month, weekStart);
  const counts = useCalendarDays({ range: gridRange, field: "any", projectId });
  const unread = useUnreadNotificationDays(gridRange);
  const show = search.show;
  const docs = useCalendarDocuments({ range: selection, field: show ?? "any", projectId });

  const slugs = useMemo(
    () => new Map((projects.data ?? []).map((p) => [p.id, p.slug])),
    [projects.data],
  );

  const single = selection.from === selection.to;
  const dateFormat = prefs?.date_format ?? "DD.MM.YYYY";
  const heading = single
    ? dayLabel(selection.from)
    : `${formatDate(dayStartMs(selection.from), dateFormat)} – ${formatDate(dayStartMs(selection.to), dateFormat)}`;
  const items = docs.data?.pages.flatMap((p) => p.items) ?? [];
  const rangeMs = rangeToMs(selection);
  const today = todayKey();

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-6 p-4 md:p-6">
      <PageTitle>Calendar</PageTitle>

      <div className="grid gap-6 lg:grid-cols-2">
        <section
          aria-label="Month"
          className="flex min-w-0 flex-col gap-3 rounded-lg border p-3 md:p-4"
        >
          <MonthGrid
            size="lg"
            range
            label="Calendar"
            month={month}
            weekStart={weekStart}
            counts={counts.data}
            unread={unread}
            selected={selection}
            onMonthChange={(m) => onSearch(withMonth(search, m), true)}
            onSelect={(r: DayRange, how) => {
              // A click on a day of another month shows that month.
              const m = how === "click" && monthOf(r.from) !== month ? monthOf(r.from) : month;
              onSearch(withSelection(search, r, m), how !== "click");
            }}
            actions={
              <>
                <Select
                  value={String(projectId)}
                  onValueChange={(v) => {
                    const { project: _p, ...rest } = search;
                    const id = Number(v);
                    onSearch(id > 0 ? { ...rest, project: id } : rest, true);
                  }}
                >
                  <SelectTrigger size="sm" className="w-44" aria-label="Project">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="0">All projects</SelectItem>
                    {(projects.data ?? []).map((p) => (
                      <SelectItem key={p.id} value={String(p.id)}>
                        {p.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={single && selection.from === today && month === monthOf(today)}
                  onClick={() =>
                    onSearch(
                      withSelection(search, { from: today, to: today }, monthOf(today)),
                      false,
                    )
                  }
                >
                  Today
                </Button>
              </>
            }
          />
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-muted-foreground text-xs">
            {counts.isError && (
              <p className="text-destructive" role="alert">
                {apiErrorMessage(counts.error, "Could not load the calendar.")}
              </p>
            )}
            <span>Numbers: notes created or modified that day.</span>
            <span className="hidden md:inline">Shift-click or drag to select several days.</span>
          </div>
        </section>

        <CalendarSummary
          range={selection}
          heading={heading}
          projectId={projectId}
          show={show}
          onShow={(s) => {
            const { show: _s, ...rest } = search;
            onSearch(s ? { ...rest, show: s } : rest, true);
          }}
          onProject={(id) => onSearch({ ...search, project: id }, true)}
          onNotifications={() => {
            const el = document.getElementById("calendar-notifications");
            el?.scrollIntoView({ behavior: "smooth", block: "start" });
          }}
        />

        <section aria-labelledby="calendar-notes" className="flex min-w-0 flex-col gap-2">
          <div className="flex items-center gap-2">
            <h2 id="calendar-notes" className="min-w-0 truncate font-semibold text-sm">
              {show === "created"
                ? "Created notes"
                : show === "modified"
                  ? "Modified notes"
                  : "Notes"}{" "}
              · {heading}
            </h2>
            {show && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="ml-auto h-7 px-2 text-xs"
                onClick={() => {
                  const { show: _s, ...rest } = search;
                  onSearch(rest, true);
                }}
              >
                Show all
              </Button>
            )}
          </div>
          {docs.isPending ? (
            <div className="flex flex-col gap-2" role="status" aria-label="Loading">
              <Skeleton className="h-12" />
              <Skeleton className="h-12" />
              <Skeleton className="h-12" />
            </div>
          ) : docs.isError ? (
            <p className="text-destructive text-sm" role="alert">
              {apiErrorMessage(docs.error, "Could not load notes.")}
            </p>
          ) : items.length === 0 ? (
            <p className="rounded-md border border-dashed p-4 text-center text-muted-foreground text-sm">
              No notes{" "}
              {show === "created"
                ? "created"
                : show === "modified"
                  ? "modified"
                  : "created or modified"}{" "}
              {single ? "on this day" : "in these days"}.
            </p>
          ) : (
            <>
              <ul className="flex flex-col divide-y rounded-md border">
                {items.map((d) => (
                  <CalendarRow
                    key={d.id}
                    doc={d}
                    range={rangeMs}
                    show={show}
                    slug={slugs.get(d.project_id)}
                    withDate={!single}
                    prefs={prefs}
                  />
                ))}
              </ul>
              {docs.hasNextPage && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="self-center"
                  disabled={docs.isFetchingNextPage}
                  onClick={() => void docs.fetchNextPage()}
                >
                  {docs.isFetchingNextPage ? "Loading…" : "Load more"}
                </Button>
              )}
            </>
          )}
        </section>

        <CalendarNotifications range={selection} heading={heading} prefs={prefs} />
      </div>
    </div>
  );
}

/**
 * One note: "Modified" when its last change lies in the range (the list's
 * sort key), else "Created" (created in the range, changed after it).
 */
function CalendarRow({
  doc,
  range,
  show,
  slug,
  withDate,
  prefs,
}: {
  doc: CalendarDocument;
  range: { from: number; to: number };
  /** The overview's filter: the row says what the list is about. */
  show: "created" | "modified" | undefined;
  slug: string | undefined;
  withDate: boolean;
  prefs: Preferences | undefined;
}) {
  const { Icon, label } = docTypeInfo(doc.type);
  const modified =
    show === "modified" ||
    (show !== "created" &&
      doc.updated_at > doc.created_at &&
      doc.updated_at >= range.from &&
      doc.updated_at < range.to);
  const at = modified ? doc.updated_at : doc.created_at;
  const by = modified ? doc.updated_by : doc.created_by;
  const className = "flex gap-3 px-3 py-2 outline-none hover:bg-accent focus-visible:bg-accent";
  const body = (
    <>
      <Icon aria-label={label} className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate font-medium text-sm">{doc.title || "Untitled"}</span>
        <span className="truncate text-muted-foreground text-xs">
          {locationLabel({
            projectName: doc.project_name,
            collectionName: doc.collection_name,
            folder: doc.folder,
          })}
        </span>
      </div>
      <span
        className="shrink-0 text-right text-muted-foreground text-xs"
        title={formatDateTime(at, prefs)}
      >
        <span className="font-medium text-foreground/80">{modified ? "Modified" : "Created"}</span>{" "}
        {withDate ? formatDateTime(at, prefs) : formatTime(at, prefs?.time_format ?? "24h")}
        <span className="block truncate">{by ? by.username : "deleted user"}</span>
      </span>
    </>
  );
  return (
    <li>
      {slug ? (
        <Link {...documentLink(doc, slug)} className={className}>
          {body}
        </Link>
      ) : (
        <Link to="/d/$docId" params={{ docId: String(doc.id) }} className={className}>
          {body}
        </Link>
      )}
    </li>
  );
}
