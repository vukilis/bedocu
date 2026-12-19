import { DownloadIcon } from "lucide-react";
import { useId, useMemo, useState } from "react";
import { buttonVariants } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  ALL,
  EMPTY_LOG_FILTER,
  isLogFiltered,
  type LogFilterState,
  logRangeInvalid,
  toLogFilter,
} from "@/features/settings/log-filter";
import { LogFilterBar, LogFilterField, LogTable } from "@/features/settings/log-view";
import { logExportUrl, useLogs } from "@/lib/api/account";
import { useAdminUsers } from "@/lib/api/admin";
import { cn } from "@/lib/utils";

/**
 * Admin → Logs (v6.0.0): every user's activity, filtered by user, date range,
 * level, area and action, and downloadable as CSV with the same filters.
 */
export function LogsPanel() {
  const id = useId();
  const [state, setState] = useState<LogFilterState>(EMPTY_LOG_FILTER);
  const filter = useMemo(() => toLogFilter(state), [state]);
  const badRange = logRangeInvalid(state);
  const logs = useLogs("admin", filter, { enabled: !badRange });
  const users = useAdminUsers();
  const sorted = useMemo(
    () => [...(users.data ?? [])].sort((a, b) => a.username.localeCompare(b.username)),
    [users.data],
  );

  const userSelect = (
    <LogFilterField id={`${id}-user`} label="User">
      <Select value={state.user} onValueChange={(v) => setState({ ...state, user: v })}>
        <SelectTrigger id={`${id}-user`} className="w-full sm:w-44">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>All users</SelectItem>
          {sorted.length > 0 && <SelectSeparator />}
          {sorted.map((u) => (
            <SelectItem key={u.id} value={String(u.id)}>
              {u.username}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </LogFilterField>
  );

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="font-semibold">Logs</h2>
            <p className="text-muted-foreground text-sm">
              Everyone's activity on this instance, newest first.
            </p>
          </div>
          {/* A plain link: the browser streams the CSV itself. */}
          <a
            href={badRange ? undefined : logExportUrl(filter)}
            download
            aria-disabled={badRange}
            className={cn(
              buttonVariants({ variant: "outline", size: "sm" }),
              badRange && "pointer-events-none opacity-50",
            )}
            title="Download every entry matching the filters as CSV"
          >
            <DownloadIcon /> Export CSV
          </a>
        </div>
        <LogFilterBar value={state} onChange={setState} extra={userSelect} />
        <LogTable logs={logs} showUser filtered={isLogFiltered(state)} badRange={badRange} />
      </CardContent>
    </Card>
  );
}
