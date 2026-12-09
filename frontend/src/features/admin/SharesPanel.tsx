import { Link } from "@tanstack/react-router";
import { CopyIcon, Link2OffIcon } from "lucide-react";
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
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useAdminRevokeShare, useAdminShares } from "@/lib/api/shares";
import type { AdminShare } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";

/** Every live public read-only link, with revoke. */
export function SharesPanel() {
  const config = useClientConfig();
  const enabled = config.data?.public_sharing ?? false;
  const shares = useAdminShares({ enabled });
  const revoke = useAdminRevokeShare();
  const prefs = usePreferences().data;
  const [confirm, setConfirm] = useState<AdminShare | null>(null);

  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url);
      toast.success("Public link copied", { description: url });
    } catch {
      toast.error("Could not access the clipboard.", { description: url });
    }
  }

  return (
    <section className="flex flex-col gap-4">
      <div>
        <h2 className="font-semibold">Public links</h2>
        <p className="text-muted-foreground text-sm">
          Read-only links that work without signing in. Archiving a note also ends its link.
        </p>
      </div>
      {config.isSuccess && !enabled ? (
        <p className="py-6 text-center text-muted-foreground text-sm">
          Public sharing is turned off on this server (BEDOCU_PUBLIC_SHARING=false).
        </p>
      ) : shares.isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10" />
          <Skeleton className="h-10" />
        </div>
      ) : shares.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(shares.error, "Could not load the public links.")}
        </p>
      ) : shares.data.length === 0 ? (
        <p className="py-6 text-center text-muted-foreground text-sm">No public links.</p>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Note</TableHead>
                <TableHead className="hidden md:table-cell">Created</TableHead>
                <TableHead className="hidden sm:table-cell">Expires</TableHead>
                <TableHead className="w-0">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {shares.data.map((s) => (
                <TableRow key={s.id}>
                  <TableCell className="whitespace-normal">
                    <div className="flex min-w-0 flex-col">
                      <Link
                        to="/d/$docId"
                        params={{ docId: String(s.document_id) }}
                        className="break-words font-medium underline-offset-4 hover:underline"
                      >
                        {s.document_title || "Untitled"}
                      </Link>
                      <span className="break-words text-muted-foreground text-xs">
                        {s.category_name}
                        <span className="sm:hidden">
                          {" · "}
                          {s.expires_at === null
                            ? "never expires"
                            : `expires ${formatDateTime(s.expires_at, prefs)}`}
                        </span>
                      </span>
                    </div>
                  </TableCell>
                  <TableCell className="hidden md:table-cell">
                    <div className="flex flex-col">
                      <span>{formatDateTime(s.created_at, prefs)}</span>
                      <span className="text-muted-foreground text-xs">
                        by {s.created_by?.username ?? "deleted user"}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell className="hidden sm:table-cell">
                    {s.expires_at === null ? "Never" : formatDateTime(s.expires_at, prefs)}
                  </TableCell>
                  <TableCell>
                    <div className="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Copy the public link of ${s.document_title}`}
                        title="Copy link"
                        onClick={() => void copy(s.url)}
                      >
                        <CopyIcon />
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Revoke the public link of ${s.document_title}`}
                        title="Revoke"
                        onClick={() => setConfirm(s)}
                      >
                        <Link2OffIcon />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <AlertDialog open={confirm !== null} onOpenChange={(o) => !o && setConfirm(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Revoke the public link?</AlertDialogTitle>
            <AlertDialogDescription>
              “{confirm?.document_title}” will no longer be readable through its link. A new link
              can be created later; the old one never works again.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (!confirm) return;
                revoke.mutate(confirm, {
                  onSuccess: () => toast.success("Public link revoked"),
                  onError: (err) => toast.error(apiErrorMessage(err, "Could not revoke the link.")),
                });
              }}
            >
              Revoke
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
