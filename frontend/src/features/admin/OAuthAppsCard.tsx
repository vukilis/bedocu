import {
  KeyRoundIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlusIcon,
  Trash2Icon,
  UsersIcon,
} from "lucide-react";
import { useState } from "react";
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
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { AppLogo } from "@/features/oauth/AppLogo";
import { CopyButton } from "@/features/settings/CopyButton";
import { apiErrorMessage } from "@/lib/api/errors";
import {
  useDeleteOAuthApp,
  useOAuthApps,
  useRotateOAuthAppSecret,
  useUpdateOAuthApp,
} from "@/lib/api/oauth-apps";
import type { OAuthAppListItem, OAuthAppWithSecret } from "@/lib/api/types";
import { formatRelative } from "@/lib/datetime";
import { OAuthAppDialog, OAuthSecretDialog } from "./OAuthAppDialog";
import { OAuthAppUsersDialog } from "./OAuthAppUsersDialog";

/** What is open for which app. */
type Open =
  | { kind: "edit"; app: OAuthAppListItem | null }
  | { kind: "users" | "rotate" | "delete"; app: OAuthAppListItem }
  | { kind: "secret"; app: OAuthAppWithSecret };

/** Admin → Applications: the OAuth app registry. */
export function OAuthAppsCard() {
  const apps = useOAuthApps();
  const [open, setOpen] = useState<Open | null>(null);
  const close = () => setOpen(null);

  return (
    <Card>
      <CardHeader className="max-sm:grid-cols-1!">
        <CardTitle>OAuth applications</CardTitle>
        <CardDescription>
          Other applications that let people sign in with their bedocu account and use bedocu for
          them (OAuth 2.0). Each user decides on a consent page what an application gets.
        </CardDescription>
        <CardAction className="max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-3 max-sm:justify-self-start">
          <Button onClick={() => setOpen({ kind: "edit", app: null })}>
            <PlusIcon aria-hidden /> Register app
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        {apps.isPending ? (
          <Skeleton className="h-16 rounded-lg" />
        ) : apps.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(apps.error, "Could not load the applications.")}
          </p>
        ) : apps.data.length === 0 ? (
          <p className="text-muted-foreground text-sm">No applications yet.</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {apps.data.map((app) => (
              <AppRow key={app.id} app={app} onOpen={setOpen} />
            ))}
          </ul>
        )}
      </CardContent>

      {open?.kind === "edit" && (
        <OAuthAppDialog
          app={open.app}
          onClose={close}
          onCreated={(app) => setOpen({ kind: "secret", app })}
        />
      )}
      {open?.kind === "secret" && <OAuthSecretDialog app={open.app} onClose={close} />}
      {open?.kind === "users" && <OAuthAppUsersDialog app={open.app} onClose={close} />}
      {open?.kind === "rotate" && (
        <RotateDialog
          app={open.app}
          onClose={close}
          onRotated={(app) => setOpen({ kind: "secret", app })}
        />
      )}
      {open?.kind === "delete" && <DeleteDialog app={open.app} onClose={close} />}
    </Card>
  );
}

function AppRow({ app, onOpen }: { app: OAuthAppListItem; onOpen: (open: Open) => void }) {
  const update = useUpdateOAuthApp();
  const toggle = (enabled: boolean) =>
    update.mutate(
      { id: app.id, enabled },
      {
        onSuccess: () => toast.success(`${app.name} turned ${enabled ? "on" : "off"}`),
        onError: (e) => toast.error(apiErrorMessage(e, `Could not change ${app.name}.`)),
      },
    );
  return (
    <li className="flex items-start gap-3 p-3">
      <AppLogo url={app.logo_url} />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="break-words font-medium text-sm">{app.name}</span>
        <span className="flex min-w-0 items-center gap-1 text-muted-foreground text-xs">
          <span className="shrink-0">Client ID</span>
          <code className="min-w-0 truncate" title={app.client_id}>
            {app.client_id}
          </code>
          <CopyButton text={app.client_id} label="Copy client ID" />
        </span>
        <ul className="flex flex-col text-muted-foreground text-xs">
          {app.redirect_uris.map((uri) => (
            <li key={uri} className="break-all">
              {uri}
            </li>
          ))}
        </ul>
        <span className="text-muted-foreground text-xs">
          {app.users === 1 ? "1 user" : `${app.users} users`}
          {app.last_used_at !== null && ` · last used ${formatRelative(app.last_used_at)}`}
          {app.created_by && ` · registered by @${app.created_by.username}`}
        </span>
      </div>
      <Switch
        checked={app.enabled}
        disabled={update.isPending}
        onCheckedChange={toggle}
        aria-label={`${app.enabled ? "Turn off" : "Turn on"} ${app.name}`}
        title={
          app.enabled ? "On" : "Off: nobody can use it, but users don't have to allow it again"
        }
        className="mt-1"
      />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${app.name}`}>
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-52">
          <DropdownMenuItem onSelect={() => onOpen({ kind: "edit", app })}>
            <PencilIcon /> Edit…
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => onOpen({ kind: "users", app })}>
            <UsersIcon /> Users…
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => onOpen({ kind: "rotate", app })}>
            <KeyRoundIcon /> New client secret…
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => onOpen({ kind: "delete", app })}>
            <Trash2Icon /> Delete…
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </li>
  );
}

function RotateDialog({
  app,
  onClose,
  onRotated,
}: {
  app: OAuthAppListItem;
  onClose: () => void;
  onRotated: (app: OAuthAppWithSecret) => void;
}) {
  const rotate = useRotateOAuthAppSecret();
  return (
    <AlertDialog open onOpenChange={(open) => !open && !rotate.isPending && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>New client secret for “{app.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            The current secret stops working at once, so the application can't sign anyone in or
            renew its access until it has the new one. Users don't have to allow it again.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={rotate.isPending}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            disabled={rotate.isPending}
            onClick={(e) => {
              e.preventDefault(); // the answer decides what shows next
              rotate.mutate(app.id, {
                onSuccess: onRotated,
                onError: (err) => {
                  toast.error(apiErrorMessage(err, "Could not replace the secret."));
                  onClose();
                },
              });
            }}
          >
            Replace secret
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function DeleteDialog({ app, onClose }: { app: OAuthAppListItem; onClose: () => void }) {
  const remove = useDeleteOAuthApp();
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{app.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            {app.users > 0
              ? `It loses access to the account of ${app.users === 1 ? "1 user" : `${app.users} users`} at once. `
              : ""}
            The client ID can't be used again. To pause the application, turn it off instead.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            className="bg-destructive text-white hover:bg-destructive/90"
            onClick={() =>
              remove.mutate(app.id, {
                onSuccess: () => toast.success(`${app.name} deleted`),
                onError: (e) =>
                  toast.error(apiErrorMessage(e, "Could not delete the application.")),
              })
            }
          >
            Delete
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
