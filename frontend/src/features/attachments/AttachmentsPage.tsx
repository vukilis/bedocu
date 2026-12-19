import { Link } from "@tanstack/react-router";
import { DownloadIcon, FileIcon, PaperclipIcon, Trash2Icon } from "lucide-react";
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
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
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
import { ProjectFilter } from "@/features/projects/ProjectFilter";
import { formatBytes } from "@/features/settings/log-labels";
import { useAttachments, useDeleteAttachment } from "@/lib/api/attachments";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { AttachmentListItem } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";

const isImage = (a: AttachmentListItem) => a.mime_type.startsWith("image/");

/** Every attachment in the readable projects: preview, download, delete. Uploads happen in the editor. */
export function AttachmentsPage() {
  const id = useId();
  const [projectId, setProjectId] = useState(0);
  const list = useAttachments(projectId);
  const prefs = usePreferences().data;
  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  // Kept after closing so the dialog contents survive their close animations.
  const [preview, setPreview] = useState<AttachmentListItem | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [deleting, setDeleting] = useState<AttachmentListItem | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);

  return (
    <>
      <Card>
        <CardContent className="flex flex-col gap-4">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div>
              <h2 className="font-semibold">Attachments</h2>
              <p className="max-w-prose text-muted-foreground text-sm">
                Files attached to notes in the projects you can read. To add one, open a note in the
                editor and use the paperclip button, or paste or drop the file into it.
              </p>
            </div>
            <div className="flex w-full items-end gap-2 sm:w-auto">
              <div className="flex w-full flex-col gap-1.5 sm:w-auto">
                <Label htmlFor={`${id}-project`} className="text-xs">
                  Project
                </Label>
                <ProjectFilter id={`${id}-project`} value={projectId} onChange={setProjectId} />
              </div>
            </div>
          </div>

          {list.isPending ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-14" />
              <Skeleton className="h-14" />
              <Skeleton className="h-14" />
            </div>
          ) : list.isError ? (
            <p className="text-destructive text-sm" role="alert">
              {apiErrorMessage(list.error, "Could not load the attachments.")}
            </p>
          ) : rows.length === 0 ? (
            <div className="flex flex-col items-center gap-3 py-16 text-center">
              <div className="flex size-12 items-center justify-center rounded-full bg-muted">
                <PaperclipIcon className="size-6 text-muted-foreground" aria-hidden="true" />
              </div>
              <p className="text-muted-foreground text-sm">
                {projectId ? "No attachments in this project." : "No attachments yet."}
              </p>
            </div>
          ) : (
            <>
              <div className="rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="w-14 sm:w-16">
                        <span className="sr-only">Preview</span>
                      </TableHead>
                      <TableHead>File</TableHead>
                      <TableHead className="hidden lg:table-cell">Document</TableHead>
                      <TableHead className="hidden md:table-cell">Uploaded</TableHead>
                      <TableHead className="w-0">
                        <span className="sr-only">Actions</span>
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rows.map((a) => (
                      <TableRow key={a.id}>
                        <TableCell>
                          {isImage(a) ? (
                            <button
                              type="button"
                              className="block size-12 overflow-hidden rounded-md border bg-muted outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                              aria-label={`Preview ${a.name}`}
                              onClick={() => {
                                setPreview(a);
                                setPreviewOpen(true);
                              }}
                            >
                              <img
                                src={a.url}
                                alt=""
                                loading="lazy"
                                decoding="async"
                                className="size-full object-cover"
                              />
                            </button>
                          ) : (
                            <div className="flex size-12 items-center justify-center rounded-md border bg-muted">
                              <FileIcon
                                className="size-5 text-muted-foreground"
                                aria-hidden="true"
                              />
                            </div>
                          )}
                        </TableCell>
                        <TableCell className="whitespace-normal">
                          <div className="flex min-w-0 flex-col gap-0.5">
                            <span className="break-all font-medium">{a.name}</span>
                            <span className="break-words text-muted-foreground text-xs">
                              {formatBytes(a.size_bytes)} · {a.project_name}
                              {/* Hidden columns below md / lg: the upload date and the document. */}
                              <span className="md:hidden">
                                {" · "}
                                {formatDateTime(a.created_at, prefs)}
                              </span>
                            </span>
                            {a.document && (
                              <span className="break-words text-muted-foreground text-xs lg:hidden">
                                in{" "}
                                {a.document.archived ? (
                                  `${a.document.title} (archived)`
                                ) : (
                                  <Link
                                    to="/d/$docId"
                                    params={{ docId: String(a.document.id) }}
                                    className="underline underline-offset-4"
                                  >
                                    {a.document.title}
                                  </Link>
                                )}
                              </span>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="hidden whitespace-normal lg:table-cell">
                          {a.document === null ? (
                            <span className="text-muted-foreground">—</span>
                          ) : a.document.archived ? (
                            <span className="text-muted-foreground">
                              {a.document.title} <span className="text-xs">(archived)</span>
                            </span>
                          ) : (
                            <Link
                              to="/d/$docId"
                              params={{ docId: String(a.document.id) }}
                              className="underline-offset-4 hover:underline"
                            >
                              {a.document.title}
                            </Link>
                          )}
                        </TableCell>
                        <TableCell className="hidden whitespace-nowrap text-muted-foreground md:table-cell">
                          <div className="flex flex-col gap-0.5">
                            <span className="tabular-nums">
                              {formatDateTime(a.created_at, prefs)}
                            </span>
                            <span className="text-xs">
                              by {a.uploaded_by?.username ?? "deleted user"}
                            </span>
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="flex justify-end gap-1">
                            <a
                              href={a.url}
                              download={a.name}
                              className={buttonVariants({ variant: "ghost", size: "icon-sm" })}
                              aria-label={`Download ${a.name}`}
                              title="Download"
                            >
                              <DownloadIcon />
                            </a>
                            {a.can_delete && (
                              <Button
                                variant="ghost"
                                size="icon-sm"
                                className="text-destructive hover:text-destructive"
                                aria-label={`Delete ${a.name}`}
                                title="Delete"
                                onClick={() => {
                                  setDeleting(a);
                                  setDeleteOpen(true);
                                }}
                              >
                                <Trash2Icon />
                              </Button>
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
              {list.hasNextPage && (
                <Button
                  variant="outline"
                  className="self-center"
                  disabled={list.isFetchingNextPage}
                  onClick={() => void list.fetchNextPage()}
                >
                  {list.isFetchingNextPage ? "Loading…" : "Load more"}
                </Button>
              )}
            </>
          )}
        </CardContent>
      </Card>

      <Dialog open={previewOpen} onOpenChange={setPreviewOpen}>
        <DialogContent className="sm:max-w-3xl">
          <DialogTitle className="break-all pr-6">{preview?.name}</DialogTitle>
          {preview && (
            <img
              src={preview.url}
              alt={preview.name}
              className="max-h-[70vh] w-full rounded-md object-contain"
            />
          )}
        </DialogContent>
      </Dialog>
      <DeleteDialog attachment={deleting} open={deleteOpen} onOpenChange={setDeleteOpen} />
    </>
  );
}

function DeleteDialog({
  attachment,
  open,
  onOpenChange,
}: {
  attachment: AttachmentListItem | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const del = useDeleteAttachment();
  const onClose = () => onOpenChange(false);
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle className="break-all">Delete “{attachment?.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Documents that link to this file will show a broken link. This cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault(); // keep the dialog open until the request finishes
              if (!attachment) return;
              del.mutate(attachment.id, {
                onSuccess: () => {
                  onClose();
                  toast.success(`Deleted ${attachment.name}`);
                },
                onError: (err) => {
                  onClose();
                  toast.error(apiErrorMessage(err, "Could not delete the attachment."));
                },
              });
            }}
          >
            Delete
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
