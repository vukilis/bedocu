import { EyeIcon } from "lucide-react";
import { useState } from "react";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { apiErrorMessage } from "@/lib/api/errors";
import { useViewerInsights } from "@/lib/api/insights";
import type { Preferences, UserRef } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { cn } from "@/lib/utils";

const nf = new Intl.NumberFormat();

function count(n: number, one: string, many: string): string {
  return `${nf.format(n)} ${n === 1 ? one : many}`;
}

/** The green ring of a user who has the note open right now. */
const ONLINE_RING = "ring-2 ring-emerald-500 ring-offset-2 ring-offset-background";

function initials(username: string) {
  return username.slice(0, 2).toUpperCase();
}

/** How many online avatars the read view shows before "+N". */
const MAX_ONLINE = 3;

/** Avatars (green ring) of the other users who are reading the note right now. */
export function OnlineViewers({ users }: { users: UserRef[] }) {
  if (users.length === 0) return null;
  const shown = users.slice(0, MAX_ONLINE);
  const names = users.map((u) => u.username).join(", ");
  const label = `${names} ${users.length === 1 ? "is" : "are"} viewing now`;
  return (
    <div
      className="mr-1 flex items-center gap-2 pl-1"
      title={label}
      role="status"
      aria-label={label}
    >
      {shown.map((u) => (
        <Avatar key={u.id} size="sm" className={ONLINE_RING}>
          <AvatarFallback>{initials(u.username)}</AvatarFallback>
        </Avatar>
      ))}
      {users.length > shown.length && (
        <span className="text-muted-foreground text-xs tabular-nums">
          +{users.length - shown.length}
        </span>
      )}
    </div>
  );
}

/**
 * Read-view button that lists who read the note and when (writers with
 * viewer insights on). Loads only when opened.
 */
export function ViewerInsightsButton({ docId, prefs }: { docId: number; prefs?: Preferences }) {
  const [open, setOpen] = useState(false);
  const q = useViewerInsights(docId, { enabled: open, live: open });
  const first = q.data?.pages[0];
  const viewers = q.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant={open ? "secondary" : "ghost"}
          size="icon"
          className="size-8"
          title="Viewers"
          aria-label="Viewers"
        >
          <EyeIcon />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-80 flex-col p-0">
        <div className="border-b px-4 py-3">
          <h2 className="font-medium text-sm">Viewers</h2>
          <p className="text-muted-foreground text-xs">
            {first
              ? `${count(first.views, "view", "views")} · ${count(first.viewers, "reader", "readers")}`
              : "Who read this note"}
          </p>
        </div>
        <div className="max-h-80 overflow-y-auto p-2">
          {q.isPending ? (
            <div className="flex flex-col gap-2 p-2">
              <Skeleton className="h-8" />
              <Skeleton className="h-8" />
            </div>
          ) : q.isError ? (
            <p role="alert" className="p-2 text-destructive text-sm">
              {apiErrorMessage(q.error)}
            </p>
          ) : viewers.length === 0 ? (
            <p className="p-2 text-muted-foreground text-sm">Nobody has read this note yet.</p>
          ) : (
            <ul className="flex flex-col">
              {viewers.map((v) => (
                <li key={v.user.id} className="flex items-center gap-3 rounded-md px-2 py-1.5">
                  <Avatar size="sm" className={cn(v.online && ONLINE_RING)}>
                    <AvatarFallback>{initials(v.user.username)}</AvatarFallback>
                  </Avatar>
                  <div className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate text-sm">{v.user.username}</span>
                    <span
                      className={cn(
                        "text-xs",
                        v.online
                          ? "text-emerald-600 dark:text-emerald-400"
                          : "text-muted-foreground",
                      )}
                      title={`First read ${formatDateTime(v.first_viewed_at, prefs)}`}
                    >
                      {v.online ? "Viewing now" : formatRelative(v.last_viewed_at)}
                    </span>
                  </div>
                  <span
                    className="text-muted-foreground text-xs tabular-nums"
                    title={count(v.view_count, "view", "views")}
                  >
                    {nf.format(v.view_count)}×
                  </span>
                </li>
              ))}
            </ul>
          )}
          {q.hasNextPage && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="w-full"
              disabled={q.isFetchingNextPage}
              onClick={() => void q.fetchNextPage()}
            >
              {q.isFetchingNextPage ? "Loading…" : "Show more"}
            </Button>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
