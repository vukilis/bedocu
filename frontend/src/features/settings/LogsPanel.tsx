import { FilterXIcon } from "lucide-react";
import { useId, useMemo, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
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
import { useLogs } from "@/lib/api/account";
import { useAdminUsers } from "@/lib/api/admin";
import { useMe } from "@/lib/api/auth";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import {
  LOG_CATEGORIES,
  LOG_LEVELS,
  type LogCategory,
  type LogFilter,
  type LogLevel,
} from "@/lib/api/types";
import { dateInputToMs, formatDateTime } from "@/lib/datetime";
import { logDetails, logLabel } from "./log-labels";

const ALL = "all";
/** Admin user filter values besides a user id. */
const ME = "me";
const EVERYONE = "everyone";

const LEVEL_BADGE: Record<LogLevel, "outline" | "secondary" | "destructive"> = {
  info: "outline",
  warn: "secondary",
  error: "destructive",
};

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export function LogsPanel() {
  const id = useId();
  const me = useMe().data;
  const isAdmin = me?.is_admin ?? false;
  const prefs = usePreferences().data;
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [level, setLevel] = useState<LogLevel | typeof ALL>(ALL);
  const [category, setCategory] = useState<LogCategory | typeof ALL>(ALL);
  const [who, setWho] = useState<string>(ME);
  const users = useAdminUsers({ enabled: isAdmin });

  const scope = isAdmin && who !== ME ? "admin" : "me";
  const filter = useMemo<LogFilter>(() => {
    const f: LogFilter = {};
    const fromMs = dateInputToMs(from);
    const toMs = dateInputToMs(to, true);
    if (fromMs !== undefined) f.from = fromMs;
    if (toMs !== undefined) f.to = toMs;
    if (level !== ALL) f.level = level;
    if (category !== ALL) f.category = category;
    if (scope === "admin" && who !== EVERYONE) f.user_id = Number(who);
    return f;
  }, [from, to, level, category, scope, who]);
  const badRange = from !== "" && to !== "" && from > to;
  const logs = useLogs(scope, filter, { enabled: !badRange });
  const rows = logs.data?.pages.flatMap((p) => p.items) ?? [];
  const filtered = from || to || level !== ALL || category !== ALL || who !== ME;
  const showUser = scope === "admin";

  return (
    <Card>
      <CardHeader>
        <CardTitle>Activity log</CardTitle>
        <CardDescription>
          {isAdmin
            ? "What you did in bedocu, newest first. As an admin you can also see everyone's activity."
            : "What you did in bedocu, newest first: sign-ins, edits and settings changes."}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="grid grid-cols-2 gap-3 sm:flex sm:flex-wrap sm:items-end">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-from`} className="text-xs">
              From
            </Label>
            <Input
              id={`${id}-from`}
              type="date"
              value={from}
              max={to || undefined}
              className="w-full sm:w-40"
              onChange={(e) => setFrom(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-to`} className="text-xs">
              To
            </Label>
            <Input
              id={`${id}-to`}
              type="date"
              value={to}
              min={from || undefined}
              className="w-full sm:w-40"
              onChange={(e) => setTo(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-level`} className="text-xs">
              Level
            </Label>
            <Select value={level} onValueChange={(v) => setLevel(v as LogLevel | typeof ALL)}>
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
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-category`} className="text-xs">
              Category
            </Label>
            <Select
              value={category}
              onValueChange={(v) => setCategory(v as LogCategory | typeof ALL)}
            >
              <SelectTrigger id={`${id}-category`} className="w-full sm:w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>All categories</SelectItem>
                {LOG_CATEGORIES.map((c) => (
                  <SelectItem key={c} value={c}>
                    {capitalize(c)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {isAdmin && (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-user`} className="text-xs">
                User
              </Label>
              <Select value={who} onValueChange={setWho}>
                <SelectTrigger id={`${id}-user`} className="w-full sm:w-44">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ME}>Only me</SelectItem>
                  <SelectItem value={EVERYONE}>All users</SelectItem>
                  {users.data && users.data.length > 0 && <SelectSeparator />}
                  {users.data
                    ?.filter((u) => u.id !== me?.id)
                    .map((u) => (
                      <SelectItem key={u.id} value={String(u.id)}>
                        {u.username}
                      </SelectItem>
                    ))}
                </SelectContent>
              </Select>
            </div>
          )}
          {filtered && (
            <Button
              variant="ghost"
              className="self-end justify-self-start"
              onClick={() => {
                setFrom("");
                setTo("");
                setLevel(ALL);
                setCategory(ALL);
                setWho(ME);
              }}
            >
              <FilterXIcon /> Clear
            </Button>
          )}
        </div>

        {badRange ? (
          <p className="text-destructive text-sm" role="alert">
            “From” is after “To”.
          </p>
        ) : logs.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
        ) : logs.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(logs.error, "Could not load the log.")}
          </p>
        ) : rows.length === 0 ? (
          <p className="py-8 text-center text-muted-foreground text-sm">
            {filtered ? "No entries match these filters." : "Nothing logged yet."}
          </p>
        ) : (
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
                                {typeof e.meta.username === "string" ? e.meta.username : "—"}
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
                              <span className="break-words text-muted-foreground text-xs">
                                {details}
                              </span>
                            )}
                            {/* Below sm the time, user and level columns are hidden: show them here. */}
                            <span className="flex flex-wrap items-center gap-x-1.5 text-muted-foreground text-xs tabular-nums sm:hidden">
                              {formatDateTime(e.created_at, prefs)}
                              {showUser && (
                                <span>
                                  ·{" "}
                                  {e.user?.username ??
                                    (typeof e.meta.username === "string" ? e.meta.username : "—")}
                                </span>
                              )}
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
        )}
      </CardContent>
    </Card>
  );
}
