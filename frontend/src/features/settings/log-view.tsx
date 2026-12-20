import type { InfiniteData, UseInfiniteQueryResult } from "@tanstack/react-query";
import { FilterXIcon } from "lucide-react";
import { type ReactNode, useId, useMemo } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { DatePicker } from "@/features/calendar/DatePicker";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import {
  LOG_CATEGORIES,
  LOG_LEVELS,
  type LogCategory,
  type LogEntry,
  type LogLevel,
  type Page,
} from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import {
  ALL,
  EMPTY_LOG_FILTER,
  isLogFiltered,
  type LogFilterState,
  updateLogFilter,
} from "./log-filter";
import { logActions, logDetails, logLabel } from "./log-labels";

// The log filters and table shared by Settings → Logs (own entries) and
// Admin → Logs (everyone's, v6.0.0).

const LEVEL_BADGE: Record<LogLevel, "outline" | "secondary" | "destructive"> = {
  info: "outline",
  warn: "secondary",
  error: "destructive",
};

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** One labelled filter control. */
export function LogFilterField({
  id,
  label,
  children,
}: {
  id: string;
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      {children}
    </div>
  );
}

/**
 * Date range, level, area and action filters after `extra` controls (e.g.
 * the admin's user filter), and a Clear button while anything is set.
 */
export function LogFilterBar({
  value,
  onChange,
  extra,
}: {
  value: LogFilterState;
  onChange: (s: LogFilterState) => void;
  extra?: ReactNode;
}) {
  const id = useId();
  const set = (patch: Partial<LogFilterState>) => onChange(updateLogFilter(value, patch));
  const actions = useMemo(
    () => logActions(value.category === ALL ? undefined : value.category),
    [value.category],
  );
  const byArea = LOG_CATEGORIES.map((c) => ({
    category: c,
    items: actions.filter((a) => a.category === c),
  })).filter((g) => g.items.length > 0);

  return (
    <div className="grid grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-end">
      {extra}
      <LogFilterField id={`${id}-from`} label="From">
        <DatePicker
          id={`${id}-from`}
          value={value.from}
          max={value.to || undefined}
          clearable
          placeholder="Any"
          className="w-full sm:w-40"
          onChange={(v) => set({ from: v })}
        />
      </LogFilterField>
      <LogFilterField id={`${id}-to`} label="To">
        <DatePicker
          id={`${id}-to`}
          value={value.to}
          min={value.from || undefined}
          clearable
          placeholder="Any"
          className="w-full sm:w-40"
          onChange={(v) => set({ to: v })}
        />
      </LogFilterField>
      <LogFilterField id={`${id}-level`} label="Level">
        <Select value={value.level} onValueChange={(v) => set({ level: v as LogLevel })}>
          <SelectTrigger id={`${id}-level`} className="w-full sm:w-32">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>All levels</SelectItem>
            {LOG_LEVELS.map((l) => (
              <SelectItem key={l} value={l}>
                {capitalize(l)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </LogFilterField>
      <LogFilterField id={`${id}-category`} label="Area">
        <Select value={value.category} onValueChange={(v) => set({ category: v as LogCategory })}>
          <SelectTrigger id={`${id}-category`} className="w-full sm:w-36">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>All areas</SelectItem>
            {LOG_CATEGORIES.map((c) => (
              <SelectItem key={c} value={c}>
                {capitalize(c)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </LogFilterField>
      <LogFilterField id={`${id}-action`} label="Action">
        <Select value={value.action} onValueChange={(v) => set({ action: v })}>
          <SelectTrigger id={`${id}-action`} className="w-full sm:w-52">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>All actions</SelectItem>
            {byArea.map((g) => (
              <SelectGroup key={g.category}>
                <SelectLabel>{capitalize(g.category)}</SelectLabel>
                {g.items.map((a) => (
                  <SelectItem key={a.value} value={a.value}>
                    {a.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            ))}
          </SelectContent>
        </Select>
      </LogFilterField>
      {isLogFiltered(value) && (
        <Button
          variant="ghost"
          className="self-end justify-self-start"
          onClick={() => onChange(EMPTY_LOG_FILTER)}
        >
          <FilterXIcon /> Clear
        </Button>
      )}
    </div>
  );
}

/** Who an entry belongs to: the user, or the username a failed sign-in tried. */
function entryUser(e: LogEntry): string | null {
  return e.user?.username ?? (typeof e.meta.username === "string" ? e.meta.username : null);
}

/**
 * The entries of a log query, newest first, with Load more. `showUser` adds
 * the User column (admin view). Hidden columns show inline below sm.
 */
export function LogTable({
  logs,
  showUser,
  filtered,
  badRange,
}: {
  logs: UseInfiniteQueryResult<InfiniteData<Page<LogEntry>>>;
  showUser: boolean;
  filtered: boolean;
  badRange: boolean;
}) {
  const prefs = usePreferences().data;
  const rows = logs.data?.pages.flatMap((p) => p.items) ?? [];

  if (badRange) {
    return (
      <p className="text-destructive text-sm" role="alert">
        “From” is after “To”.
      </p>
    );
  }
  if (logs.isPending) {
    return (
      <div className="flex flex-col gap-2">
        <Skeleton className="h-10" />
        <Skeleton className="h-10" />
        <Skeleton className="h-10" />
      </div>
    );
  }
  if (logs.isError) {
    return (
      <p className="text-destructive text-sm" role="alert">
        {apiErrorMessage(logs.error, "Could not load the log.")}
      </p>
    );
  }
  if (rows.length === 0) {
    return (
      <p className="py-8 text-center text-muted-foreground text-sm">
        {filtered ? "No entries match these filters." : "Nothing logged yet."}
      </p>
    );
  }
  return (
    <>
      <div className="rounded-lg border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="hidden w-40 sm:table-cell">Time</TableHead>
              {showUser && <TableHead className="hidden sm:table-cell">User</TableHead>}
              <TableHead className="hidden w-20 sm:table-cell">Level</TableHead>
              <TableHead>Event</TableHead>
              <TableHead className="hidden md:table-cell">IP</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((e) => {
              const details = logDetails(e);
              return (
                <TableRow key={e.id}>
                  <TableCell className="hidden whitespace-nowrap text-muted-foreground tabular-nums sm:table-cell">
                    {formatDateTime(e.created_at, prefs)}
                  </TableCell>
                  {showUser && (
                    <TableCell className="hidden whitespace-nowrap sm:table-cell">
                      {e.user ? (
                        e.user.username
                      ) : (
                        // Anonymous (failed sign-in) or a deleted account.
                        <span
                          className="text-muted-foreground italic"
                          title="Not linked to an existing account"
                        >
                          {entryUser(e) ?? "—"}
                        </span>
                      )}
                    </TableCell>
                  )}
                  <TableCell className="hidden sm:table-cell">
                    <Badge variant={LEVEL_BADGE[e.level] ?? "outline"}>{e.level}</Badge>
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    <div className="flex flex-col gap-0.5">
                      <span>
                        {logLabel(e)}{" "}
                        <span className="text-muted-foreground text-xs">· {e.category}</span>
                      </span>
                      {details && (
                        <span className="break-words text-muted-foreground text-xs">{details}</span>
                      )}
                      {/* Below sm the time, user and level columns are hidden: show them here. */}
                      <span className="flex flex-wrap items-center gap-x-1.5 text-muted-foreground text-xs tabular-nums sm:hidden">
                        {formatDateTime(e.created_at, prefs)}
                        {showUser && <span>· {entryUser(e) ?? "—"}</span>}
                        {e.level !== "info" && (
                          <Badge variant={LEVEL_BADGE[e.level] ?? "outline"}>{e.level}</Badge>
                        )}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell className="hidden text-muted-foreground tabular-nums md:table-cell">
                    {e.ip || "—"}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>
      {logs.hasNextPage && (
        <Button
          variant="outline"
          className="self-center"
          disabled={logs.isFetchingNextPage}
          onClick={() => void logs.fetchNextPage()}
        >
          {logs.isFetchingNextPage ? "Loading…" : "Load more"}
        </Button>
      )}
    </>
  );
}
