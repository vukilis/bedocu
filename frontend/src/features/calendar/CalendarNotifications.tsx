// The calendar page's Notifications column: what notified me in the
// selected day or range, and the note it was about (AGENTS.md v7.0.0
// Calendar).
import { useNavigate } from "@tanstack/react-router";
import AtSignIcon from "lucide-react/icons/at-sign";
import FlagIcon from "lucide-react/icons/flag";
import PencilIcon from "lucide-react/icons/pencil";
import WebhookIcon from "lucide-react/icons/webhook";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { notificationParts, notificationVerb } from "@/features/topnav/notification-text";
import { useNotificationsInRange } from "@/lib/api/calendar";
import { apiErrorMessage } from "@/lib/api/errors";
import { useMarkNotificationsRead } from "@/lib/api/refs";
import type { Notification, Preferences } from "@/lib/api/types";
import type { DayRange } from "@/lib/calendar";
import { formatDateTime, formatTime } from "@/lib/datetime";
import { cn } from "@/lib/utils";

const ICONS = {
  mention: AtSignIcon,
  change: PencilIcon,
  flagged: FlagIcon,
  webhook_disabled: WebhookIcon,
};

export function CalendarNotifications({
  range,
  heading,
  prefs,
}: {
  range: DayRange;
  /** The selected day or range, as the notes column shows it. */
  heading: string;
  prefs: Preferences | undefined;
}) {
  const list = useNotificationsInRange(range);
  const markRead = useMarkNotificationsRead();
  const navigate = useNavigate();
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const single = range.from === range.to;

  const open = (n: Notification) => {
    if (n.read_at === null) markRead.mutate({ id: n.id });
    if (n.document) {
      void navigate({ to: "/d/$docId", params: { docId: String(n.document.id) } });
    } else if (n.webhook?.instance) {
      void navigate({ to: "/admin", search: { tab: "applications" } });
    } else {
      void navigate({ to: "/settings", search: { tab: "webhooks" } });
    }
  };

  return (
    <section aria-labelledby="calendar-notifications" className="flex min-w-0 flex-col gap-2">
      <h2 id="calendar-notifications" className="scroll-mt-4 truncate font-semibold text-sm">
        Notifications · {heading}
      </h2>
      {list.isPending ? (
        <div className="flex flex-col gap-2" role="status" aria-label="Loading">
          <Skeleton className="h-12" />
          <Skeleton className="h-12" />
        </div>
      ) : list.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(list.error, "Could not load notifications.")}
        </p>
      ) : items.length === 0 ? (
        <p className="rounded-md border border-dashed p-4 text-center text-muted-foreground text-sm">
          No notifications {single ? "on this day" : "in these days"}.
        </p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {items.map((n) => {
            const unread = n.read_at === null;
            const { who, title } = notificationParts(n);
            const Icon = ICONS[n.kind] ?? AtSignIcon;
            return (
              <li key={n.id}>
                <button
                  type="button"
                  onClick={() => open(n)}
                  className={cn(
                    "flex w-full gap-3 px-3 py-2 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent",
                    !unread && "text-muted-foreground",
                  )}
                >
                  <Icon
                    className="mt-0.5 size-4 shrink-0 text-muted-foreground"
                    aria-hidden="true"
                  />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium text-foreground">{title}</span>
                    <span className="block truncate text-muted-foreground text-xs">
                      {who}{" "}
                      {n.webhook
                        ? "switched off this webhook"
                        : `${notificationVerb(n.kind)} this note`}
                    </span>
                  </span>
                  <span
                    className="shrink-0 text-right text-muted-foreground text-xs"
                    title={formatDateTime(n.created_at, prefs)}
                  >
                    {single
                      ? formatTime(n.created_at, prefs?.time_format ?? "24h")
                      : formatDateTime(n.created_at, prefs)}
                  </span>
                  {unread && (
                    <>
                      <span
                        className="mt-1.5 size-2 shrink-0 rounded-full bg-destructive"
                        aria-hidden="true"
                      />
                      <span className="sr-only">Unread</span>
                    </>
                  )}
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {list.hasNextPage && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="self-center"
          disabled={list.isFetchingNextPage}
          onClick={() => void list.fetchNextPage()}
        >
          {list.isFetchingNextPage ? "Loading…" : "Load more"}
        </Button>
      )}
    </section>
  );
}
