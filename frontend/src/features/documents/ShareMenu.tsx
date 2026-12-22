import { CopyIcon, GlobeIcon, LinkIcon, Share2Icon } from "lucide-react";
import { useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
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
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useCreateShare, useDocumentShares, useRevokeShare } from "@/lib/api/shares";
import type { Document, ShareExpiryDays } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { IconButton, useCopyLink } from "./DocumentActions";
import { PanelAction, PanelSheet } from "./PanelSheet";

type ShareDoc = Pick<Document, "id" | "project_id" | "dir" | "slug" | "title">;

const EXPIRY: { days: ShareExpiryDays; label: string }[] = [
  { days: 0, label: "Never" },
  { days: 1, label: "1 day" },
  { days: 7, label: "7 days" },
  { days: 30, label: "30 days" },
];

async function copy(url: string, what: string) {
  try {
    await navigator.clipboard.writeText(url);
    toast.success(`${what} copied`, { description: url });
  } catch {
    toast.error("Could not access the clipboard.", { description: url });
  }
}

/**
 * Share button of a note (read view and editor). Everyone gets "Copy link"
 * (the readable /docs/... path, needs a login). Users who can write the
 * project also manage the public read-only link (/s/<token>) when the
 * server allows public sharing. On phones the choice opens as a bottom panel.
 */
export function ShareMenu({ doc, canWrite }: { doc: ShareDoc; canWrite: boolean }) {
  const copyLink = useCopyLink(doc);
  const config = useClientConfig();
  const [publicOpen, setPublicOpen] = useState(false);
  const [panelOpen, setPanelOpen] = useState(false);
  const desktop = useMediaQuery(DESKTOP_QUERY);

  if (!canWrite || !config.data?.public_sharing) {
    return (
      <IconButton label="Copy link" onClick={copyLink}>
        <LinkIcon />
      </IconButton>
    );
  }
  const trigger = (
    <Button
      type="button"
      variant={!desktop && panelOpen ? "secondary" : "ghost"}
      size="icon"
      className="size-8"
      title="Share"
      aria-label="Share"
      onClick={desktop ? undefined : () => setPanelOpen(true)}
    >
      <Share2Icon />
    </Button>
  );
  if (!desktop) {
    return (
      <>
        {trigger}
        <PanelSheet open={panelOpen} onOpenChange={setPanelOpen} title="Share">
          <PanelAction
            icon={<LinkIcon />}
            onClick={() => {
              setPanelOpen(false);
              void copyLink();
            }}
          >
            Copy link (sign-in required)
          </PanelAction>
          <PanelAction
            icon={<GlobeIcon />}
            onClick={() => {
              setPanelOpen(false);
              setPublicOpen(true);
            }}
          >
            Public link…
          </PanelAction>
        </PanelSheet>
        <PublicLinkDialog doc={doc} open={publicOpen} onOpenChange={setPublicOpen} />
      </>
    );
  }
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => void copyLink()}>
            <LinkIcon />
            Copy link (sign-in required)
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setPublicOpen(true)}>
            <GlobeIcon />
            Public link…
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <PublicLinkDialog doc={doc} open={publicOpen} onOpenChange={setPublicOpen} />
    </>
  );
}

function PublicLinkDialog({
  doc,
  open,
  onOpenChange,
}: {
  doc: ShareDoc;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const shares = useDocumentShares(doc.id, { enabled: open });
  const create = useCreateShare(doc.id);
  const revoke = useRevokeShare(doc.id);
  const prefs = usePreferences().data;
  const [expiry, setExpiry] = useState<ShareExpiryDays>(0);
  const urlId = useId();
  const expiryId = useId();
  const share = shares.data?.[0];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Public link</DialogTitle>
          <DialogDescription>
            Anyone with the link can read “{doc.title || "Untitled"}” without signing in. They can't
            edit it or see other notes.
          </DialogDescription>
        </DialogHeader>
        {shares.isPending ? (
          <Skeleton className="h-9 w-full" />
        ) : shares.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {apiErrorMessage(shares.error, "Could not load the public link.")}
          </p>
        ) : share ? (
          <div className="flex flex-col gap-2">
            <Label htmlFor={urlId}>Link</Label>
            <div className="flex gap-2">
              <Input
                id={urlId}
                value={share.url}
                readOnly
                onFocus={(e) => e.currentTarget.select()}
                className="font-mono text-xs"
              />
              <Button
                type="button"
                variant="outline"
                onClick={() => void copy(share.url, "Public link")}
              >
                <CopyIcon />
                Copy
              </Button>
            </div>
            <p className="text-muted-foreground text-xs">
              {share.expires_at === null
                ? "Never expires."
                : `Expires ${formatDateTime(share.expires_at, prefs)}.`}{" "}
              Created {formatDateTime(share.created_at, prefs)} by{" "}
              {share.created_by?.username ?? "deleted user"}. Archiving the note also ends the link.
            </p>
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            <Label htmlFor={expiryId}>Expires after</Label>
            <Select
              value={String(expiry)}
              onValueChange={(v) => setExpiry(Number(v) as ShareExpiryDays)}
            >
              <SelectTrigger id={expiryId} className="w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent position="popper" align="start">
                {EXPIRY.map((o) => (
                  <SelectItem key={o.days} value={String(o.days)}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">This note has no public link yet.</p>
          </div>
        )}
        <DialogFooter>
          {share ? (
            <Button
              type="button"
              variant="destructive"
              disabled={revoke.isPending}
              onClick={() =>
                revoke.mutate(share.id, {
                  onSuccess: () => toast.success("Public link revoked"),
                  onError: (err) => toast.error(apiErrorMessage(err, "Could not revoke the link.")),
                })
              }
            >
              Revoke link
            </Button>
          ) : (
            <Button
              type="button"
              disabled={create.isPending || shares.isPending || shares.isError}
              onClick={() =>
                create.mutate(expiry, {
                  onSuccess: (s) => void copy(s.url, "Public link"),
                  onError: (err) =>
                    toast.error(apiErrorMessage(err, "Could not create the public link.")),
                })
              }
            >
              Create public link
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
