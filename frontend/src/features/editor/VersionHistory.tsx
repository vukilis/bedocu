import { FilePenLineIcon, HistoryIcon, LinkIcon, RotateCcwIcon } from "lucide-react";
import { lazy, Suspense, useState } from "react";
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
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { editorTextSize, noteFont } from "@/features/documents/reading";
import { useEmbeds } from "@/features/embeds/use-embeds";
import { conflictCurrent } from "@/lib/api/documents";
import { useEmojiMap } from "@/lib/api/emojis";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Document, Preferences, VersionSummary } from "@/lib/api/types";
import { useRestoreVersion, useVersion, useVersions } from "@/lib/api/versions";
import { formatDateTime } from "@/lib/datetime";
import { cn } from "@/lib/utils";
import { historyEntries, linkMarkerLabel } from "./version-entries";

const Preview = lazy(() => import("./Preview"));
const VersionDiff = lazy(() => import("./VersionDiff"));

export interface VersionHistoryProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  doc: Document;
  /** The editor's base version (sent as If-Match on restore). */
  baseVersion: number;
  /** Current draft content (the diff's right side). */
  current: string;
  dirty: boolean;
  readOnly: boolean;
  prefs: Preferences | undefined;
  syntaxTheme: string;
  dark: boolean;
  onRestored: (doc: Document) => void;
}

/** Side panel listing a document's versions; a click opens view/diff/restore. */
export function VersionHistory(props: VersionHistoryProps) {
  const { open, onOpenChange, doc, prefs } = props;
  const versions = useVersions(doc.id, { enabled: open });
  const [selected, setSelected] = useState<VersionSummary | null>(null);
  const items = versions.data?.pages.flatMap((p) => p.items) ?? [];
  const markers = versions.data?.pages.flatMap((p) => p.markers ?? []) ?? [];
  const entries = historyEntries(items, markers, doc.external_edit_at);

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent className="w-80 gap-0 sm:max-w-80">
          <SheetHeader>
            <SheetTitle className="flex items-center gap-2">
              <HistoryIcon className="size-4" /> Version history
            </SheetTitle>
            <SheetDescription>
              Newest first. Select a version to view, compare or restore it.
            </SheetDescription>
          </SheetHeader>
          <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-4">
            {versions.isPending && (
              <div className="flex flex-col gap-2 p-2">
                <Skeleton className="h-10" />
                <Skeleton className="h-10" />
                <Skeleton className="h-10" />
              </div>
            )}
            {versions.isError && (
              <p className="p-2 text-destructive text-sm">
                {apiErrorMessage(versions.error, "Could not load versions.")}
              </p>
            )}
            {versions.isSuccess && items.length === 0 && (
              <p className="p-2 text-muted-foreground text-sm">No versions yet.</p>
            )}
            <ul className="flex flex-col">
              {entries.map((e) => {
                if (e.kind === "links") {
                  const m = e.marker;
                  return (
                    <li
                      key={`links-${m.at}-${m.from}`}
                      className="flex items-start gap-2 px-2 py-1.5 text-muted-foreground text-xs"
                      title={`${m.from} → ${m.to}`}
                    >
                      <LinkIcon className="mt-0.5 size-3 shrink-0" />
                      <span className="min-w-0">
                        <span className="block truncate">{linkMarkerLabel(m)}</span>
                        <span>
                          {formatDateTime(m.at, prefs)}
                          {m.user && <> · {m.user.username}</>}
                        </span>
                      </span>
                    </li>
                  );
                }
                if (e.kind === "external") {
                  return (
                    <li
                      key={`external-${e.at}`}
                      className="flex items-start gap-2 px-2 py-1.5 text-muted-foreground text-xs"
                    >
                      <FilePenLineIcon className="mt-0.5 size-3 shrink-0" />
                      <span>Edited outside bedocu · {formatDateTime(e.at, prefs)}</span>
                    </li>
                  );
                }
                const { version: v, index: i } = e;
                return (
                  <li key={v.id}>
                    <button
                      type="button"
                      onClick={() => setSelected(v)}
                      className={cn(
                        "flex w-full flex-col items-start rounded-md px-2 py-2 text-left text-sm hover:bg-accent",
                        selected?.id === v.id && "bg-accent",
                      )}
                    >
                      <span className="font-medium">
                        {formatDateTime(v.created_at, prefs)}
                        {i === 0 && v.version === doc.version && (
                          <span className="ml-2 font-normal text-muted-foreground text-xs">
                            current
                          </span>
                        )}
                      </span>
                      <span className="text-muted-foreground text-xs">
                        v{v.version} · {v.created_by?.username ?? "deleted user"} ·{" "}
                        {formatSize(v.size_bytes)}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
            {versions.hasNextPage && (
              <Button
                variant="ghost"
                size="sm"
                className="mt-2 w-full"
                disabled={versions.isFetchingNextPage}
                onClick={() => void versions.fetchNextPage()}
              >
                {versions.isFetchingNextPage ? "Loading…" : "Load older versions"}
              </Button>
            )}
          </div>
        </SheetContent>
      </Sheet>
      <VersionDialog {...props} version={selected} onClose={() => setSelected(null)} />
    </>
  );
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

function VersionDialog({
  version,
  onClose,
  doc,
  baseVersion,
  current,
  dirty,
  readOnly,
  prefs,
  syntaxTheme,
  dark,
  onRestored,
  onOpenChange,
}: VersionHistoryProps & { version: VersionSummary | null; onClose: () => void }) {
  const [mode, setMode] = useState<"view" | "diff">("view");
  const full = useVersion(doc.id, version?.id ?? null);
  const restore = useRestoreVersion();
  const emojis = useEmojiMap();
  const embeds = useEmbeds();

  function doRestore() {
    if (!version) return;
    restore.mutate(
      { docId: doc.id, versionId: version.id, baseVersion },
      {
        onSuccess: (saved) => {
          toast.success(`Restored the version from ${formatDateTime(version.created_at, prefs)}`);
          onRestored(saved);
          onClose();
          onOpenChange(false);
        },
        onError: (err) => {
          if (conflictCurrent(err)) {
            toast.error("The note changed in the meantime. Reload it and try again.");
          } else {
            toast.error(apiErrorMessage(err, "Could not restore the version."));
          }
        },
      },
    );
  }

  return (
    <Dialog open={version !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="flex h-[85svh] flex-col sm:max-w-6xl">
        <DialogHeader>
          <DialogTitle>
            {version ? `Version from ${formatDateTime(version.created_at, prefs)}` : "Version"}
          </DialogTitle>
          <DialogDescription>
            v{version?.version} by {version?.created_by?.username ?? "deleted user"}
            {full.data && full.data.title !== doc.title && <> · title “{full.data.title}”</>}
          </DialogDescription>
        </DialogHeader>
        <div className="flex gap-1" role="tablist">
          <Button
            size="sm"
            role="tab"
            aria-selected={mode === "view"}
            variant={mode === "view" ? "secondary" : "ghost"}
            onClick={() => setMode("view")}
          >
            View
          </Button>
          <Button
            size="sm"
            role="tab"
            aria-selected={mode === "diff"}
            variant={mode === "diff" ? "secondary" : "ghost"}
            onClick={() => setMode("diff")}
          >
            Compare with current
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-hidden rounded-md border">
          {full.isPending && <Skeleton className="h-full w-full" />}
          {full.isError && (
            <p className="p-4 text-destructive text-sm">
              {apiErrorMessage(full.error, "Could not load the version.")}
            </p>
          )}
          {full.isSuccess && (
            <Suspense fallback={<Skeleton className="h-full w-full" />}>
              {mode === "view" ? (
                <Preview
                  className="h-full"
                  source={full.data.content}
                  projectId={doc.project_id}
                  dir={doc.dir}
                  docType={full.data.type ?? doc.type}
                  emojis={emojis}
                  embeds={embeds}
                  syntaxTheme={syntaxTheme}
                  fontSize={prefs?.note_text_size ?? 16}
                  font={noteFont(prefs?.note_font)}
                />
              ) : (
                <VersionDiff
                  original={full.data.content}
                  modified={current}
                  syntaxTheme={syntaxTheme}
                  dark={dark}
                  fontSize={editorTextSize(prefs)}
                />
              )}
            </Suspense>
          )}
        </div>
        {mode === "diff" && (
          <p className="text-muted-foreground text-xs">
            Left: this version. Right: the note as it is in the editor now.
          </p>
        )}
        <DialogFooter className="items-center gap-2">
          {!readOnly && dirty && (
            <span className="text-muted-foreground text-xs sm:mr-auto">
              Restoring discards your unsaved changes.
            </span>
          )}
          <Button variant="outline" onClick={onClose}>
            Close
          </Button>
          {!readOnly && (
            <Button onClick={doRestore} disabled={!full.isSuccess || restore.isPending}>
              <RotateCcwIcon />
              {restore.isPending ? "Restoring…" : "Restore this version"}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
