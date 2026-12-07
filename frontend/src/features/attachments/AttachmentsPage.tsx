import { Link } from "@tanstack/react-router";
import { DownloadIcon, FileIcon, PaperclipIcon, Trash2Icon, UploadIcon } from "lucide-react";
import { useId, useRef, useState } from "react";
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
import { CategoryFilter } from "@/features/categories/CategoryFilter";
import { formatBytes } from "@/features/settings/log-labels";
import { PageTitle } from "@/features/topnav/slot";
import { useAttachments, useDeleteAttachment, useUploadAttachment } from "@/lib/api/attachments";
import { useCategories } from "@/lib/api/categories";
import { useClientConfig } from "@/lib/api/config";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { AttachmentListItem } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";

const isImage = (a: AttachmentListItem) => a.mime_type.startsWith("image/");

/** Every attachment in the readable categories: preview, download, delete, upload. */
export function AttachmentsPage() {
  const id = useId();
  const [categoryId, setCategoryId] = useState(0);
  const list = useAttachments(categoryId);
  const prefs = usePreferences().data;
  const config = useClientConfig().data;
  const category = useCategories().data?.find((c) => c.id === categoryId);
  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  // Kept after closing so the dialog contents survive their close animations.
  const [preview, setPreview] = useState<AttachmentListItem | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [deleting, setDeleting] = useState<AttachmentListItem | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);

  return (
    <>
      <PageTitle>Attachments</PageTitle>
      <div className="mx-auto flex w-full max-w-5xl flex-col gap-4 p-4 sm:p-6">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <p className="max-w-prose text-muted-foreground text-sm">
            Files uploaded to the categories you can read.
            {config && ` Uploads can be up to ${config.max_upload_mb} MB.`}
          </p>
          <div className="flex items-end gap-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-category`} className="text-xs">
                Category
              </Label>
              <CategoryFilter id={`${id}-category`} value={categoryId} onChange={setCategoryId} />
            </div>
            <UploadButton
              categoryId={category?.can_write ? category.id : 0}
              maxUploadMB={config?.max_upload_mb}
              accept={config?.allowed_upload_types.join(",")}
            />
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
              {categoryId ? "No attachments in this category." : "No attachments yet."}
            </p>
          </div>
        ) : (
          <>
            <div className="rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-16">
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
                            <FileIcon className="size-5 text-muted-foreground" aria-hidden="true" />
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="whitespace-normal">
                        <div className="flex min-w-0 flex-col gap-0.5">
                          <span className="break-all font-medium">{a.name}</span>
                          <span className="text-muted-foreground text-xs">
                            {formatBytes(a.size_bytes)} · {a.category_name}
                          </span>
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
      </div>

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

/** Uploads into the selected category (0: none selected or read-only → disabled). */
function UploadButton({
  categoryId,
  maxUploadMB,
  accept,
}: {
  categoryId: number;
  maxUploadMB: number | undefined;
  accept: string | undefined;
}) {
  const input = useRef<HTMLInputElement>(null);
  const upload = useUploadAttachment();
  return (
    <>
      <Button
        variant="outline"
        disabled={categoryId === 0 || upload.isPending}
        title={categoryId === 0 ? "Choose a category you can edit to upload into" : undefined}
        onClick={() => input.current?.click()}
      >
        <UploadIcon /> {upload.isPending ? "Uploading…" : "Upload"}
      </Button>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        accept={accept}
        onChange={(e) => {
          const files = [...(e.target.files ?? [])];
          e.target.value = ""; // the same file can be picked again
          for (const file of files) {
            if (maxUploadMB && file.size > maxUploadMB * 1024 * 1024) {
              toast.error(`${file.name} is larger than ${maxUploadMB} MB.`);
              continue;
            }
            upload.mutate(
              { categoryId, file },
              {
                onSuccess: (a) => toast.success(`Uploaded ${a.name}`),
                onError: (err) =>
                  toast.error(apiErrorMessage(err, `Could not upload ${file.name}.`)),
              },
            );
          }
        }}
      />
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
