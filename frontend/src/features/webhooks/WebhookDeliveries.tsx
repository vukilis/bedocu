import { ChevronRightIcon, RotateCwIcon } from "lucide-react";
import { useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { CopyButton } from "@/features/settings/CopyButton";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { Webhook, WebhookDelivery } from "@/lib/api/types";
import { useRedeliverWebhook, useWebhookDeliveries, type WebhookScope } from "@/lib/api/webhooks";
import { formatDateTime } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { StateBadge } from "./StateBadge";
import { deliveryResult, deliveryState, eventLabel, nextAttempt } from "./webhooks";

/** The delivery log of a webhook, newest first. */
export function WebhookDeliveries({
  scope,
  webhook,
  onClose,
}: {
  scope: WebhookScope;
  webhook: Webhook;
  onClose: () => void;
}) {
  const log = useWebhookDeliveries(scope, webhook.id);
  const items = log.data?.pages.flatMap((p) => p.items) ?? [];
  const maxAttempts = log.data?.pages[0]?.max_attempts ?? 0;
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[90dvh] flex-col sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="break-words pr-6">Deliveries of “{webhook.name}”</DialogTitle>
          <DialogDescription>
            What was sent in the last 14 days. A delivery that fails is repeated for about nine
            hours before bedocu gives up.
          </DialogDescription>
        </DialogHeader>
        <div className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
          {log.isPending ? (
            <div className="flex flex-col gap-2" role="status" aria-label="Loading">
              <Skeleton className="h-12" />
              <Skeleton className="h-12" />
            </div>
          ) : log.isError ? (
            <p className="text-destructive text-sm" role="alert">
              {apiErrorMessage(log.error, "Could not load the deliveries.")}
            </p>
          ) : items.length === 0 ? (
            <p className="rounded-md border border-dashed p-6 text-center text-muted-foreground text-sm">
              Nothing sent yet. Send a test to see if the receiver answers.
            </p>
          ) : (
            <ul className="flex flex-col divide-y rounded-lg border">
              {items.map((d) => (
                <DeliveryRow
                  key={d.id}
                  scope={scope}
                  webhook={webhook}
                  delivery={d}
                  maxAttempts={maxAttempts}
                />
              ))}
            </ul>
          )}
          {log.hasNextPage && (
            <Button
              variant="outline"
              size="sm"
              className="mx-auto mt-3 flex"
              disabled={log.isFetchingNextPage}
              onClick={() => void log.fetchNextPage()}
            >
              {log.isFetchingNextPage ? "Loading…" : "Load more"}
            </Button>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

function DeliveryRow({
  scope,
  webhook,
  delivery: d,
  maxAttempts,
}: {
  scope: WebhookScope;
  webhook: Webhook;
  delivery: WebhookDelivery;
  maxAttempts: number;
}) {
  const id = useId();
  const prefs = usePreferences().data;
  const [open, setOpen] = useState(false);
  const redeliver = useRedeliverWebhook(scope);
  const result = deliveryResult(d);
  const ping = d.event_type === "ping";
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
        className="flex w-full items-start gap-2 px-3 py-2 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent"
      >
        <ChevronRightIcon
          className={cn(
            "mt-0.5 size-4 shrink-0 text-muted-foreground transition-transform",
            open && "rotate-90",
          )}
          aria-hidden="true"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="font-medium">{eventLabel(d.event_type)}</span>
            <StateBadge state={deliveryState(d)} />
          </span>
          <span className="break-words text-muted-foreground text-xs">
            {[
              formatDateTime(d.created_at, prefs),
              !ping && d.attempts > 0 && `${d.attempts} of ${maxAttempts} tries`,
              result,
              d.next_attempt_at !== null && nextAttempt(d.next_attempt_at),
            ]
              .filter(Boolean)
              .join(" · ")}
          </span>
        </span>
      </button>
      {open && (
        <div id={id} className="flex flex-col gap-2 border-t bg-muted/30 px-3 py-2">
          <dl className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1 text-xs">
            <dt className="text-muted-foreground">Event</dt>
            <dd className="font-mono">{d.event_type}</dd>
            <dt className="text-muted-foreground">Delivery ID</dt>
            <dd className="flex min-w-0 items-center gap-1 font-mono">
              <span className="min-w-0 break-all">{d.delivery}</span>
              <CopyButton text={d.delivery} label="Copy delivery ID" />
            </dd>
            {d.delivered_at !== null && (
              <>
                <dt className="text-muted-foreground">Delivered</dt>
                <dd>{formatDateTime(d.delivered_at, prefs)}</dd>
              </>
            )}
          </dl>
          <pre className="max-h-64 overflow-auto rounded-md border bg-background p-2 font-mono text-xs">
            {JSON.stringify(d.payload, null, 2)}
          </pre>
          <Button
            variant="outline"
            size="sm"
            className="self-start"
            disabled={!webhook.enabled || redeliver.isPending}
            title={webhook.enabled ? undefined : "Switch the webhook on first"}
            onClick={() =>
              redeliver.mutate(
                { id: webhook.id, deliveryId: d.id },
                {
                  onSuccess: () => toast.success("Sending again"),
                  onError: (e) => toast.error(apiErrorMessage(e, "Could not send it again.")),
                },
              )
            }
          >
            <RotateCwIcon /> Send again
          </Button>
        </div>
      )}
    </li>
  );
}
