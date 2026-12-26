import { useNavigate } from "@tanstack/react-router";
import {
  AtSignIcon,
  BellIcon,
  BellOffIcon,
  CheckCheckIcon,
  FlagIcon,
  PencilIcon,
  WebhookIcon,
  XIcon,
} from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import {
  useDeleteNotification,
  useMarkNotificationsRead,
  useMarkNotificationsSeen,
  useNotifications,
  useUnreadNotifications,
} from "@/lib/api/refs";
import type { Notification } from "@/lib/api/types";
import { formatRelative } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { notificationParts, notificationVerb } from "./notification-text";

/** "99+" above 99. */
function badge(n: number): string {
  return n > 99 ? "99+" : String(n);
}

const ICONS = {
  mention: AtSignIcon,
  change: PencilIcon,
  flagged: FlagIcon,
  webhook_disabled: WebhookIcon,
};

function NotificationItem({
  n,
  onOpen,
  onDismiss,
}: {
  n: Notification;
  onOpen: (n: Notification) => void;
  onDismiss: (n: Notification) => void;
}) {
  const unread = n.read_at === null;
  const { who, title } = notificationParts(n);
  const Icon = ICONS[n.kind] ?? AtSignIcon;
  return (
    <li className="group flex items-start gap-1 rounded-md hover:bg-accent focus-within:bg-accent">
      <button
        type="button"
        onClick={() => onOpen(n)}
        className={cn(
          "flex min-w-0 flex-1 items-start gap-2 rounded-md py-2 pl-2 text-left text-sm outline-none",
          !unread && "text-muted-foreground",
        )}
      >
        <Icon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="min-w-0 flex-1">
          <span className="block">
            <span className="font-medium text-foreground">{who}</span> {notificationVerb(n.kind)}{" "}
            <span className="font-medium text-foreground">{title}</span>
          </span>
          <span className="block text-muted-foreground text-xs">
            {formatRelative(n.created_at)}
          </span>
        </span>
        {unread && (
          <>
            <span className="mt-1.5 size-2 shrink-0 rounded-full bg-primary" aria-hidden="true" />
            <span className="sr-only">Unread</span>
          </>
        )}
      </button>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="mt-1 mr-1 size-7 shrink-0 text-muted-foreground hover:text-foreground"
        aria-label={`Dismiss notification about ${title}`}
        title="Dismiss"
        onClick={() => onDismiss(n)}
      >
        <XIcon />
      </Button>
    </li>
  );
}

/**
 * Bell in the top bar. A badge counts the notifications that arrived since
 * the panel was last opened; opening it marks them seen and the badge goes.
 * Unread entries keep their dot until the note is opened; × dismisses one.
 * With silent notifications on, the bell is crossed out and has no badge.
 */
export function NotificationBell() {
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const counts = useUnreadNotifications().data;
  const unread = counts?.unread ?? 0;
  const unseen = counts?.unseen ?? 0;
  const list = useNotifications(open);
  const markRead = useMarkNotificationsRead();
  const markSeen = useMarkNotificationsSeen();
  const dismiss = useDeleteNotification();
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  // Silent mode: the server reports nothing unseen, so there is no badge.
  const silent = usePreferences().data?.silent_notifications ?? false;
  const label = silent
    ? "Notifications (silent)"
    : unseen > 0
      ? `Notifications (${unseen} new)`
      : "Notifications";

  const openItem = (n: Notification) => {
    if (n.read_at === null) markRead.mutate({ id: n.id });
    setOpen(false);
    if (n.document) {
      void navigate({ to: "/d/$docId", params: { docId: String(n.document.id) } });
    } else if (n.webhook?.instance) {
      void navigate({ to: "/admin", search: { tab: "applications" } });
    } else {
      void navigate({ to: "/settings", search: { tab: "webhooks" } });
    }
  };

  return (
    <Popover
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        if (!o) return;
        void list.refetch();
        if (unseen > 0) markSeen.mutate();
      }}
    >
      <PopoverTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={label}
          title={label}
          className="relative"
        >
          {silent ? <BellOffIcon /> : <BellIcon />}
          {!silent && unseen > 0 && (
            <span className="-right-0.5 -top-0.5 absolute flex h-4 min-w-4" aria-hidden="true">
              <span className="absolute inset-0 animate-ping rounded-full bg-destructive opacity-60 [animation-iteration-count:3] motion-reduce:hidden" />
              <span className="relative flex h-4 min-w-4 items-center justify-center rounded-full bg-destructive px-1 font-medium text-[10px] text-white leading-none">
                {badge(unseen)}
              </span>
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 p-0">
        <div className="flex items-center justify-between border-b px-3 py-2">
          <h2 className="font-semibold text-sm">Notifications</h2>
          <Button
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs"
            disabled={unread === 0 || markRead.isPending}
            onClick={() => markRead.mutate({})}
          >
            <CheckCheckIcon />
            Mark all read
          </Button>
        </div>
        <div className="max-h-96 overflow-y-auto p-1">
          {list.isPending ? (
            <div className="flex flex-col gap-2 p-2">
              <Skeleton className="h-4 w-full" />
              <Skeleton className="h-4 w-2/3" />
            </div>
          ) : list.isError ? (
            <p className="p-3 text-destructive text-sm">
              {apiErrorMessage(list.error, "Could not load notifications.")}
            </p>
          ) : items.length === 0 ? (
            <p className="p-3 text-center text-muted-foreground text-sm">
              Nothing yet. When someone @mentions you in a note, or edits a note you follow, it
              shows up here.
            </p>
          ) : (
            <ul>
              {items.map((n) => (
                <NotificationItem
                  key={n.id}
                  n={n}
                  onOpen={openItem}
                  onDismiss={(d) => dismiss.mutate(d.id)}
                />
              ))}
            </ul>
          )}
          {list.hasNextPage && (
            <Button
              variant="ghost"
              size="sm"
              className="w-full"
              disabled={list.isFetchingNextPage}
              onClick={() => void list.fetchNextPage()}
            >
              Load more
            </Button>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
