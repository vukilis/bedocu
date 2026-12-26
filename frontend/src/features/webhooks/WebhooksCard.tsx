import {
  KeyRoundIcon,
  ListIcon,
  PencilIcon,
  PlusIcon,
  SendIcon,
  Trash2Icon,
  WebhookIcon,
} from "lucide-react";
import { type ReactNode, useState } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { CopyButton } from "@/features/settings/CopyButton";
import { RowMenuTrigger } from "@/features/settings/manager-ui";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Webhook, WebhookList } from "@/lib/api/types";
import {
  useDeleteWebhook,
  useRotateWebhookSecret,
  useTestWebhook,
  useUpdateWebhook,
  useWebhooks,
  type WebhookScope,
} from "@/lib/api/webhooks";
import { StateBadge } from "./StateBadge";
import { WebhookDeliveries } from "./WebhookDeliveries";
import { WebhookDialog } from "./WebhookDialog";
import { deliveryResult, eventLabel, eventSummary, webhookState } from "./webhooks";

type Open =
  | { what: "create" }
  | { what: "edit" | "log" | "rotate" | "delete"; id: number }
  | { what: "secret"; name: string; secret: string; rotated: boolean };

/** Webhooks of the user (scope "me") or of the whole instance ("admin"). */
export function WebhooksCard({
  scope,
  title,
  description,
}: {
  scope: WebhookScope;
  title: string;
  description: ReactNode;
}) {
  const hooks = useWebhooks(scope);
  const [open, setOpen] = useState<Open | null>(null);
  const close = () => setOpen(null);
  const data = hooks.data;
  const full = data !== undefined && data.items.length >= data.max;
  const current = open && "id" in open ? (data?.items.find((w) => w.id === open.id) ?? null) : null;

  return (
    <Card>
      <CardHeader className="max-sm:grid-cols-1!">
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
        <CardAction className="max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-3 max-sm:justify-self-start">
          <Button
            disabled={!data?.secret_key_configured || full}
            onClick={() => setOpen({ what: "create" })}
          >
            <PlusIcon /> New webhook
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {data && !data.secret_key_configured && (
          <p className="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
            Webhooks are signed, and the server can't store signing secrets yet.{" "}
            {scope === "admin" ? "Set" : "An admin has to set"}{" "}
            <code className="text-xs">BEDOCU_SECRET_KEY</code> in{" "}
            <code className="text-xs">.env</code> and restart bedocu.
          </p>
        )}
        {hooks.isPending ? (
          <Skeleton className="h-20" />
        ) : hooks.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(hooks.error, "Could not load webhooks.")}
          </p>
        ) : hooks.data.items.length === 0 ? (
          <p className="text-muted-foreground text-sm">There are no webhooks yet.</p>
        ) : (
          <ul className="flex flex-col divide-y rounded-lg border">
            {hooks.data.items.map((w) => (
              <WebhookRow key={w.id} scope={scope} webhook={w} list={hooks.data} onOpen={setOpen} />
            ))}
          </ul>
        )}
        {full && (
          <p className="text-muted-foreground text-sm">
            There are {data.max} webhooks, the most allowed. Delete one to create another.
          </p>
        )}
      </CardContent>
      {data && open?.what === "create" && (
        <WebhookDialog
          scope={scope}
          webhook={null}
          list={data}
          onCreated={(name, secret) => setOpen({ what: "secret", name, secret, rotated: false })}
          onClose={close}
        />
      )}
      {data && current && open?.what === "edit" && (
        <WebhookDialog
          scope={scope}
          webhook={current}
          list={data}
          onCreated={close}
          onClose={close}
        />
      )}
      {current && open?.what === "log" && (
        <WebhookDeliveries scope={scope} webhook={current} onClose={close} />
      )}
      {current && open?.what === "rotate" && (
        <RotateDialog
          scope={scope}
          webhook={current}
          onRotated={(secret) =>
            setOpen({ what: "secret", name: current.name, secret, rotated: true })
          }
          onClose={close}
        />
      )}
      {current && open?.what === "delete" && (
        <DeleteDialog scope={scope} webhook={current} onClose={close} />
      )}
      {open?.what === "secret" && <SecretDialog {...open} onClose={close} />}
    </Card>
  );
}

function WebhookRow({
  scope,
  webhook: w,
  list,
  onOpen,
}: {
  scope: WebhookScope;
  webhook: Webhook;
  list: WebhookList;
  onOpen: (open: Open) => void;
}) {
  const update = useUpdateWebhook(scope);
  const test = useTestWebhook(scope);
  const state = webhookState(w, scope === "admin");
  // Shows the wanted position while the request runs.
  const on = update.isPending ? (update.variables.patch.enabled ?? w.enabled) : w.enabled;

  const sendTest = () =>
    test.mutate(w.id, {
      onSuccess: (d) => {
        if (d.status === "ok") toast.success(`Test delivered (${deliveryResult(d)})`);
        else toast.error(`Test failed: ${deliveryResult(d)}`);
      },
      onError: (e) => toast.error(apiErrorMessage(e, "Could not send the test.")),
    });

  return (
    <li className="flex items-start gap-3 px-3 py-3">
      <WebhookIcon
        className="mt-0.5 size-5 shrink-0 text-muted-foreground max-sm:hidden"
        aria-hidden="true"
      />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex flex-wrap items-center gap-2 font-medium text-sm">
          <span className="min-w-0 break-words">{w.name}</span>
          <StateBadge state={state} />
        </span>
        <span className="truncate font-mono text-muted-foreground text-xs" title={w.url}>
          {w.url}
        </span>
        <span
          className="text-muted-foreground text-xs"
          title={w.event_types.map(eventLabel).join("\n")}
        >
          {[
            eventSummary(w.event_types, list.event_types),
            w.project_name && `only “${w.project_name}”`,
            scope === "admin" && w.created_by && `made by @${w.created_by}`,
          ]
            .filter(Boolean)
            .join(" · ")}
        </span>
        {state.detail && (
          <span
            className={
              state.tone === "error"
                ? "text-destructive text-xs"
                : "text-amber-700 text-xs dark:text-amber-400"
            }
          >
            {state.detail}
          </span>
        )}
        <span className="mt-1 flex flex-wrap gap-2 max-sm:[&_svg]:hidden">
          <Button variant="outline" size="sm" disabled={test.isPending} onClick={sendTest}>
            <SendIcon /> {test.isPending ? "Sending…" : "Send test"}
          </Button>
          <Button variant="outline" size="sm" onClick={() => onOpen({ what: "log", id: w.id })}>
            <ListIcon /> Deliveries
          </Button>
        </span>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <Switch
          aria-label={`${w.name} is on`}
          checked={on}
          disabled={update.isPending}
          onCheckedChange={(enabled) =>
            update.mutate(
              { id: w.id, patch: { enabled } },
              { onError: (e) => toast.error(apiErrorMessage(e, "Could not change the webhook.")) },
            )
          }
        />
        <DropdownMenu>
          <RowMenuTrigger label={`Actions for ${w.name}`} />
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => onOpen({ what: "edit", id: w.id })}>
              <PencilIcon /> Edit…
            </DropdownMenuItem>
            <DropdownMenuItem
              disabled={!list.secret_key_configured}
              onSelect={() => onOpen({ what: "rotate", id: w.id })}
            >
              <KeyRoundIcon /> New signing secret…
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => onOpen({ what: "delete", id: w.id })}
            >
              <Trash2Icon /> Delete…
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </li>
  );
}

/** The signing secret, shown once after creating or rotating. */
function SecretDialog({
  name,
  secret,
  rotated,
  onClose,
}: {
  name: string;
  secret: string;
  rotated: boolean;
  onClose: () => void;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // It is shown once: no closing by a stray click outside.
        onInteractOutside={(e) => e.preventDefault()}
        className="sm:max-w-lg"
      >
        <DialogHeader>
          <DialogTitle>Copy the signing secret</DialogTitle>
          <DialogDescription>
            It is shown only now. The receiver of “{name}” needs it to check that a request really
            comes from bedocu.
            {rotated && " Requests are signed with it from now on; the old one no longer works."}
          </DialogDescription>
        </DialogHeader>
        <div className="flex items-center gap-1 rounded-md border bg-muted/40 py-1 pr-1 pl-3">
          <code className="min-w-0 flex-1 select-all break-all font-mono text-sm">{secret}</code>
          <CopyButton text={secret} label="Copy secret" />
        </div>
        <DialogFooter>
          <Button type="button" onClick={onClose}>
            I've saved it
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RotateDialog({
  scope,
  webhook,
  onRotated,
  onClose,
}: {
  scope: WebhookScope;
  webhook: Webhook;
  onRotated: (secret: string) => void;
  onClose: () => void;
}) {
  const rotate = useRotateWebhookSecret(scope);
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>New signing secret for “{webhook.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            The old secret stops working at once: the receiver refuses requests until you give it
            the new one.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            disabled={rotate.isPending}
            onClick={(e) => {
              e.preventDefault(); // stays open until the secret arrives
              rotate.mutate(webhook.id, {
                onSuccess: (w) => onRotated(w.secret),
                onError: (err) => {
                  toast.error(apiErrorMessage(err, "Could not create a new secret."));
                  onClose();
                },
              });
            }}
          >
            Create new secret
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function DeleteDialog({
  scope,
  webhook,
  onClose,
}: {
  scope: WebhookScope;
  webhook: Webhook;
  onClose: () => void;
}) {
  const remove = useDeleteWebhook(scope);
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{webhook.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Nothing more is sent to it, and its delivery log is deleted. This can't be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={() =>
              // A promise: this dialog is unmounted before the answer comes.
              void remove.mutateAsync(webhook.id).then(
                () => toast.success("Webhook deleted"),
                (e) => toast.error(apiErrorMessage(e, "Could not delete the webhook.")),
              )
            }
          >
            Delete webhook
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
