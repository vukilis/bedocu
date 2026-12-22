import { EllipsisIcon, EyeIcon, GlobeIcon, UserRoundIcon } from "lucide-react";
import { useState } from "react";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { apiErrorMessage } from "@/lib/api/errors";
import { useViewerInsights } from "@/lib/api/insights";
import type { Preferences, UserRef } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { cn } from "@/lib/utils";
import { PanelSheet } from "./PanelSheet";

const nf = new Intl.NumberFormat();

function count(n: number, one: string, many: string): string {
  return `${nf.format(n)} ${n === 1 ? one : many}`;
}

/** The green ring of a user who has the note open right now. */
const ONLINE_RING = "ring-2 ring-emerald-500 ring-offset-2 ring-offset-background";

function initials(username: string) {
  return username.slice(0, 2).toUpperCase();
}

/** How many online avatars the read view header shows before "…". */
const MAX_ONLINE = 3;

/**
 * Who is reading the note right now, in the read view header (large
 * screens): avatars (green ring) of other signed-in users, at most
 * MAX_ONLINE, then a round "…" naming the rest in its tooltip, and
 * "Guest +N" for people on its public link. Fixed width, so the group never
 * grows into the buttons next to it; the Viewers panel lists everyone.
 */
export function OnlineViewers({
  users,
  guests = 0,
  className,
}: {
  users: UserRef[];
  /** People reading the note through its public link. */
  guests?: number;
  className?: string;
}) {
  if (users.length === 0 && guests === 0) return null;
  const shown = users.slice(0, MAX_ONLINE);
  const rest = users.slice(MAX_ONLINE);
  const parts = [];
  if (users.length > 0) parts.push(users.map((u) => u.username).join(", "));
  if (guests > 0) parts.push(count(guests, "guest", "guests"));
  const label = `Viewing now: ${parts.join(" and ")}`;
  return (
    <div
      className={cn("mr-1 flex shrink-0 items-center gap-2 pl-1", className)}
      title={label}
      role="status"
      aria-label={label}
    >
      {shown.map((u) => (
        <Avatar key={u.id} size="sm" className={ONLINE_RING}>
          <AvatarFallback>{initials(u.username)}</AvatarFallback>
        </Avatar>
      ))}
      {rest.length > 0 && (
        <span
          className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground ring-2 ring-border ring-offset-2 ring-offset-background"
          title={`${rest.length} more: ${rest.map((u) => u.username).join(", ")}`}
        >
          <EllipsisIcon className="size-3.5" aria-hidden="true" />
        </span>
      )}
      {guests > 0 && (
        <span
          className="flex h-6 shrink-0 items-center gap-1 rounded-full border border-dashed px-2 text-muted-foreground text-xs tabular-nums"
          title={`${count(guests, "guest is", "guests are")} reading through the public link`}
        >
          <GlobeIcon className="size-3.5" aria-hidden="true" />
          Guest +{nf.format(guests)}
        </span>
      )}
    </div>
  );
}

/** How many guest bubbles the Viewers panel draws before "+N" (guests are anonymous). */
const MAX_GUEST_BUBBLES = 50;

/**
 * Guests on the note's public link right now, as a row of anonymous bubbles
 * that scrolls sideways (top of the Viewers popover and phone panel).
 */
function GuestStrip({ guests }: { guests: number }) {
  if (guests === 0) return null;
  const drawn = Math.min(guests, MAX_GUEST_BUBBLES);
  return (
    <section aria-label="Guests" className="border-b px-2 pt-2 pb-1">
      <p className="flex items-center gap-1.5 px-2 font-medium text-muted-foreground text-xs">
        <GlobeIcon className="size-3.5" aria-hidden="true" />
        Guests · {nf.format(guests)}
        <span className="font-normal">· public link, viewing now</span>
      </p>
      <ul className="flex gap-1 overflow-x-auto overscroll-x-contain px-1 pt-2 pb-2 [scrollbar-width:thin]">
        {Array.from({ length: drawn }, (_, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: guests are anonymous; the index is their label
          <li key={i} className="flex w-12 shrink-0 flex-col items-center gap-1.5">
            <Avatar size="sm" className={ONLINE_RING}>
              <AvatarFallback>
                <UserRoundIcon className="size-3.5" aria-hidden="true" />
              </AvatarFallback>
            </Avatar>
            <span className="w-full truncate text-center text-[11px] text-muted-foreground">
              Guest {i + 1}
            </span>
          </li>
        ))}
        {guests > drawn && (
          <li className="flex w-12 shrink-0 flex-col items-center gap-1.5">
            <span className="flex size-6 items-center justify-center rounded-full bg-muted text-[10px] text-muted-foreground tabular-nums">
              +{guests - drawn}
            </span>
          </li>
        )}
      </ul>
    </section>
  );
}

/**
 * Read-view button that lists who read the note and when (writers with
 * viewer insights on). Loads only when opened. A popover from md up, a
 * bottom panel on phones.
 */
export function ViewerInsightsButton({
  docId,
  prefs,
  guests = 0,
}: {
  docId: number;
  prefs?: Preferences;
  /** Guests on the note's public link right now (a sideways row on top). */
  guests?: number;
}) {
  const [open, setOpen] = useState(false);
  const q = useViewerInsights(docId, { enabled: open, live: open });
  const first = q.data?.pages[0];
  const viewers = q.data?.pages.flatMap((p) => p.items) ?? [];

  const desktop = useMediaQuery(DESKTOP_QUERY);
  const summary = first
    ? `${count(first.views, "view", "views")} · ${count(first.viewers, "reader", "readers")}`
    : "Who read this note";
  const trigger = (
    <Button
      type="button"
      variant={open ? "secondary" : "ghost"}
      size="icon"
      className="size-8"
      title="Viewers"
      aria-label="Viewers"
      onClick={desktop ? undefined : () => setOpen(true)}
    >
      <EyeIcon />
    </Button>
  );
  const list = (
    <div className={cn("max-h-80 overflow-y-auto", desktop && "p-2")}>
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
                    v.online ? "text-emerald-600 dark:text-emerald-400" : "text-muted-foreground",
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
  );

  if (!desktop) {
    return (
      <>
        {trigger}
        <PanelSheet open={open} onOpenChange={setOpen} title="Viewers" description={summary}>
          <GuestStrip guests={guests} />
          {list}
        </PanelSheet>
      </>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent align="end" className="flex w-80 flex-col p-0">
        <div className="border-b px-4 py-3">
          <h2 className="font-medium text-sm">Viewers</h2>
          <p className="text-muted-foreground text-xs">{summary}</p>
        </div>
        <GuestStrip guests={guests} />
        {list}
      </PopoverContent>
    </Popover>
  );
}
