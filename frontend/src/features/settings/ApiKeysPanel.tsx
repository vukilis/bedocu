import { KeyIcon, PencilIcon, PlusIcon } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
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
import { Badge } from "@/components/ui/badge";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { useMyApiKeys, useRenameApiKey, useRevokeApiKey } from "@/lib/api/api-keys";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { ApiKey } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { ApiKeyCreateDialog } from "./ApiKeyCreateDialog";
import { scopeText } from "./api-keys";
import { FormError } from "./FormError";

/** Settings → Developer → API keys: list, create, rename and revoke. */
export function ApiKeysPanel() {
  const keys = useMyApiKeys();
  const [creating, setCreating] = useState(false);
  const [renaming, setRenaming] = useState<ApiKey | null>(null);
  const [revoking, setRevoking] = useState<ApiKey | null>(null);
  const data = keys.data;
  const full = data !== undefined && data.items.length >= data.max_keys;

  return (
    <Card>
      <CardHeader className="max-sm:grid-cols-1!">
        <CardTitle>API keys</CardTitle>
        <CardDescription>
          Let scripts and other apps use bedocu as you, limited to what you pick for each key. Send
          the key in the <code className="text-xs">Authorization: Bearer</code> header.
        </CardDescription>
        <CardAction className="max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-3 max-sm:justify-self-start">
          <Button disabled={!data || full} onClick={() => setCreating(true)}>
            <PlusIcon /> New key
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {keys.isPending ? (
          <Skeleton className="h-20" />
        ) : keys.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(keys.error, "Could not load API keys.")}
          </p>
        ) : keys.data.items.length === 0 ? (
          <p className="text-muted-foreground text-sm">You have no API keys yet.</p>
        ) : (
          <ul className="flex flex-col divide-y rounded-lg border">
            {keys.data.items.map((k) => (
              <KeyRow
                key={k.id}
                apiKey={k}
                onRename={() => setRenaming(k)}
                onRevoke={() => setRevoking(k)}
              />
            ))}
          </ul>
        )}
        {full && (
          <p className="text-muted-foreground text-sm">
            You have {data.max_keys} keys, the most allowed. Revoke one to create another.
          </p>
        )}
      </CardContent>
      {creating && data && (
        <ApiKeyCreateDialog
          scopes={data.scopes}
          maxExpiryDays={data.max_expiry_days}
          onClose={() => setCreating(false)}
        />
      )}
      {renaming && <RenameDialog apiKey={renaming} onClose={() => setRenaming(null)} />}
      {revoking && <RevokeDialog apiKey={revoking} onClose={() => setRevoking(null)} />}
    </Card>
  );
}

function KeyRow({
  apiKey: k,
  onRename,
  onRevoke,
}: {
  apiKey: ApiKey;
  onRename: () => void;
  onRevoke: () => void;
}) {
  const prefs = usePreferences().data;
  return (
    <li className="flex items-start gap-3 px-3 py-3">
      <KeyIcon className="mt-0.5 size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex flex-wrap items-center gap-2 font-medium text-sm">
          <span className="break-words">{k.name}</span>
          <code className="font-normal text-muted-foreground text-xs">bdk_{k.prefix}_…</code>
          {k.expired && <Badge variant="destructive">Expired</Badge>}
        </span>
        <span className="flex flex-wrap gap-1">
          {k.scopes.map((s) => (
            <Badge key={s} variant="secondary" title={s}>
              {scopeText(s)}
            </Badge>
          ))}
        </span>
        <span className="text-muted-foreground text-xs">
          Created {formatDateTime(k.created_at, prefs)} ·{" "}
          {k.last_used_at
            ? `last used ${formatRelative(k.last_used_at)}${k.last_used_ip ? ` from ${k.last_used_ip}` : ""}`
            : "never used"}{" "}
          ·{" "}
          {k.expires_at
            ? `${k.expired ? "expired" : "expires"} ${formatDateTime(k.expires_at, prefs)}`
            : "no expiry"}
        </span>
      </div>
      <div className="flex shrink-0 gap-1">
        <Button
          variant="ghost"
          size="icon"
          className="size-8"
          aria-label={`Rename ${k.name}`}
          title="Rename"
          onClick={onRename}
        >
          <PencilIcon />
        </Button>
        <Button variant="outline" size="sm" onClick={onRevoke}>
          Revoke
        </Button>
      </div>
    </li>
  );
}

function RenameDialog({ apiKey, onClose }: { apiKey: ApiKey; onClose: () => void }) {
  const id = useId();
  const rename = useRenameApiKey();
  const [name, setName] = useState(apiKey.name);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    rename.mutate({ id: apiKey.id, name }, { onSuccess: onClose });
  };
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>Rename API key</DialogTitle>
            <DialogDescription>The key itself keeps working.</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor={id}>Name</Label>
            <Input
              id={id}
              maxLength={64}
              autoFocus
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <FormError error={rename.error} fallback="Could not rename the key." />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={name.trim() === "" || rename.isPending}>
              Rename
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function RevokeDialog({ apiKey, onClose }: { apiKey: ApiKey; onClose: () => void }) {
  const revoke = useRevokeApiKey();
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Revoke “{apiKey.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Anything that uses this key stops working at once. This can't be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={() =>
              revoke.mutate(apiKey.id, {
                onSuccess: () => toast.success("API key revoked"),
                onError: (e) => toast.error(apiErrorMessage(e, "Could not revoke the key.")),
              })
            }
          >
            Revoke key
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
