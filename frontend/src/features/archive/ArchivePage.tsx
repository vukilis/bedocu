import { useNavigate } from "@tanstack/react-router";
import { ArchiveIcon, ArchiveRestoreIcon, Trash2Icon } from "lucide-react";
import { useId, useState } from "react";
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
import { Card, CardContent } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { ProjectFilter } from "@/features/projects/ProjectFilter";
import { useArchive, usePurgeDocument, useRestoreDocument } from "@/lib/api/archive";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { ArchivedDocument } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { locationLabel } from "@/lib/location-label";

/** Archived documents of the readable projects: restore or delete for good. */
export function ArchivePage() {
  const id = useId();
  const [projectId, setProjectId] = useState(0);
  const archive = useArchive(projectId);
  const prefs = usePreferences().data;
  const retentionDays = useClientConfig().data?.archive_retention_days ?? 0;
  const restore = useRestoreDocument();
  const navigate = useNavigate();
  // Kept after closing so the dialog text survives its close animation.
  const [purging, setPurging] = useState<ArchivedDocument | null>(null);
  const [purgeOpen, setPurgeOpen] = useState(false);
  const rows = archive.data?.pages.flatMap((p) => p.items) ?? [];

  const onRestore = (doc: ArchivedDocument) =>
    restore.mutate(doc.id, {
      onSuccess: (d) =>
        toast.success(`Restored “${d.title}”`, {
          action: {
            label: "Open",
            onClick: () => void navigate({ to: "/d/$docId", params: { docId: String(d.id) } }),
          },
        }),
      onError: (err) => toast.error(apiErrorMessage(err, "Could not restore the document.")),
    });

  return (
    <>
      <Card>
        <CardContent className="flex flex-col gap-4">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div>
              <h2 className="font-semibold">Archive</h2>
              <p className="max-w-prose text-muted-foreground text-sm">
                Archived documents are hidden from the sidebar and search. Restore one to put it
                back where it was, or delete it for good together with its version history.
                {retentionDays > 0 &&
                  ` Documents are deleted automatically ${retentionDays} ${retentionDays === 1 ? "day" : "days"} after they were archived.`}
              </p>
            </div>
            <div className="flex w-full flex-col gap-1.5 sm:w-auto">
              <Label htmlFor={`${id}-project`} className="text-xs">
                Project
              </Label>
              <ProjectFilter id={`${id}-project`} value={projectId} onChange={setProjectId} />
            </div>
          </div>

          {archive.isPending ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10" />
              <Skeleton className="h-10" />
              <Skeleton className="h-10" />
            </div>
          ) : archive.isError ? (
            <p className="text-destructive text-sm" role="alert">
              {apiErrorMessage(archive.error, "Could not load the archive.")}
            </p>
          ) : rows.length === 0 ? (
            <div className="flex flex-col items-center gap-3 py-16 text-center">
              <div className="flex size-12 items-center justify-center rounded-full bg-muted">
                <ArchiveIcon className="size-6 text-muted-foreground" aria-hidden="true" />
              </div>
              <p className="text-muted-foreground text-sm">
                {projectId ? "No archived documents in this project." : "The archive is empty."}
              </p>
            </div>
          ) : (
            <>
              <div className="rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Document</TableHead>
                      <TableHead className="hidden md:table-cell">Archived</TableHead>
                      <TableHead className="w-0">
                        <span className="sr-only">Actions</span>
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rows.map((doc) => (
                      <TableRow key={doc.id}>
                        <TableCell className="whitespace-normal">
                          <div className="flex flex-col gap-0.5">
                            <span className="flex items-center gap-1.5 font-medium">
                              <DocTypeIcon type={doc.type} className="text-muted-foreground" />
                              {doc.title}
                            </span>
                            <span className="break-words text-muted-foreground text-xs">
                              {locationLabel({
                                projectName: doc.project_name,
                                collectionName: doc.collection_name,
                                folder: doc.folder,
                              })}
                              <span className="md:hidden">
                                {" · "}
                                {formatDateTime(doc.archived_at, prefs)}
                                {retentionDays > 0 &&
                                  ` · ${expiryLabel(doc.archived_at, retentionDays)}`}
                              </span>
                            </span>
                          </div>
                        </TableCell>
                        <TableCell className="hidden whitespace-nowrap text-muted-foreground md:table-cell">
                          <div className="flex flex-col gap-0.5">
                            <span className="tabular-nums">
                              {formatDateTime(doc.archived_at, prefs)}
                            </span>
                            <span className="text-xs">
                              by {doc.archived_by?.username ?? "deleted user"}
                            </span>
                            {retentionDays > 0 && (
                              <span className="text-xs">
                                {expiryLabel(doc.archived_at, retentionDays)}
                              </span>
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          {doc.can_write ? (
                            <div className="flex justify-end gap-1">
                              <Button
                                variant="outline"
                                size="sm"
                                disabled={restore.isPending && restore.variables === doc.id}
                                onClick={() => onRestore(doc)}
                              >
                                <ArchiveRestoreIcon /> Restore
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                className="text-destructive hover:text-destructive"
                                aria-label={`Delete “${doc.title}” permanently`}
                                title="Delete permanently"
                                onClick={() => {
                                  setPurging(doc);
                                  setPurgeOpen(true);
                                }}
                              >
                                <Trash2Icon />
                              </Button>
                            </div>
                          ) : (
                            <span className="block text-right text-muted-foreground text-xs">
                              Read only
                            </span>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
              {archive.hasNextPage && (
                <Button
                  variant="outline"
                  className="self-center"
                  disabled={archive.isFetchingNextPage}
                  onClick={() => void archive.fetchNextPage()}
                >
                  {archive.isFetchingNextPage ? "Loading…" : "Load more"}
                </Button>
              )}
            </>
          )}
        </CardContent>
      </Card>
      <PurgeDialog doc={purging} open={purgeOpen} onOpenChange={setPurgeOpen} />
    </>
  );
}

const DAY_MS = 24 * 60 * 60 * 1000;

/** When the retention job deletes an archived document (it runs hourly). */
function expiryLabel(archivedAt: number, retentionDays: number): string {
  const left = archivedAt + retentionDays * DAY_MS - Date.now();
  if (left <= DAY_MS) return "Deleted within a day";
  const days = Math.floor(left / DAY_MS);
  return `Deleted in ${days} ${days === 1 ? "day" : "days"}`;
}

function PurgeDialog({
  doc,
  open,
  onOpenChange,
}: {
  doc: ArchivedDocument | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const purge = usePurgeDocument();
  const onClose = () => onOpenChange(false);
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{doc?.title}” permanently?</AlertDialogTitle>
          <AlertDialogDescription>
            The document and its whole version history are deleted. Its attachments stay. This
            cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={purge.isPending}
            onClick={(e) => {
              e.preventDefault(); // keep the dialog open until the request finishes
              if (!doc) return;
              purge.mutate(doc.id, {
                onSuccess: () => {
                  onClose();
                  toast.success(`Deleted “${doc.title}”`);
                },
                onError: (err) => {
                  onClose();
                  toast.error(apiErrorMessage(err, "Could not delete the document."));
                },
              });
            }}
          >
            Delete permanently
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
