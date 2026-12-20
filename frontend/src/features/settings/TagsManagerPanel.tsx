// Settings → Tags (v7.0.0): every tag of the readable notes with its count.
// A tag is only "#tag" text in notes, so renaming, merging and removing
// rewrite the notes the user can write (POST /tags/rename, /tags/remove).
import { Link } from "@tanstack/react-router";
import {
  ChevronDownIcon,
  ChevronRightIcon,
  HashIcon,
  MergeIcon,
  TextCursorInputIcon,
  Trash2Icon,
} from "lucide-react";
import { Fragment, useState } from "react";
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { apiErrorMessage } from "@/lib/api/errors";
import { useRewriteTag, useTagDocuments, useTags } from "@/lib/api/tags";
import type { TagCount, TagRewriteResult, TagRewriteSkip } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { ManagerHeader, ManagerState, NameDialog, RowMenuTrigger } from "./manager-ui";

type DialogState = { kind: "rename" | "merge" | "remove"; tag: string };

const SKIP_REASON: Record<TagRewriteSkip["reason"], string> = {
  read_only: "read-only for you",
  locked: "being edited by someone else",
  conflict: "changed meanwhile",
  content_blocked: "blocked by a content rule",
  error: "could not be saved",
};

/** Lower case, no leading "#" or spaces, like the server reads it. */
export function cleanTagInput(s: string): string {
  return s.trim().replace(/^#/, "").toLowerCase();
}

/** Tags whose name contains the filter ("#" ignored), sorted as the server sends them. */
export function filterTags(tags: readonly TagCount[], filter: string): TagCount[] {
  const f = cleanTagInput(filter);
  return f ? tags.filter((t) => t.tag.includes(f)) : [...tags];
}

/** The toast after a rename or remove. */
function reportRewrite(r: TagRewriteResult, done: string) {
  const notes = `${r.changed} ${r.changed === 1 ? "note" : "notes"}`;
  if (r.skipped.length === 0) {
    toast.success(`${done} in ${notes}`);
  } else {
    const reasons = [...new Set(r.skipped.map((s) => SKIP_REASON[s.reason]))].join(", ");
    toast.warning(`${done} in ${notes}; ${r.skipped.length} skipped (${reasons})`);
  }
  if (r.remaining) toast.info("More notes carry the tag: run it again to finish.");
}

/**
 * Every tag of the notes the user can read, filterable. Rename and merge
 * rewrite "#old" to the new name in every
 * note the user can write; Remove drops the "#" so the word stays.
 */
export function TagsManagerPanel() {
  const tags = useTags();
  const rewrite = useRewriteTag();
  const [filter, setFilter] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [dialog, setDialog] = useState<DialogState | null>(null);
  const close = (o: boolean) => {
    if (!o) setDialog(null);
  };
  const all = tags.data ?? [];
  const rows = filterTags(all, filter);
  const target = dialog?.tag ?? "";

  async function rename(to: string, verb: string) {
    const clean = cleanTagInput(to);
    const r = await rewrite.mutateAsync({ from: target, to: clean });
    setDialog(null);
    if (open === target) setOpen(null);
    reportRewrite(r, `${verb} #${target} → #${clean}`);
  }

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <ManagerHeader
          title="Tags"
          description={
            <>
              Tags are <code>#words</code> in your notes; <code>#linux/arch</code> is one tag of its
              own. Renaming, merging and removing rewrite the notes you can edit, each saved as a
              new version.
            </>
          }
          filter={filter}
          onFilterChange={setFilter}
          filterLabel="Filter tags"
        />
        <ManagerState
          pending={tags.isPending}
          error={tags.error}
          errorText="Could not load tags."
          empty={rows.length === 0}
          emptyText={
            filter ? "No tag matches the filter." : "No tags yet. Write #tag in a note to add one."
          }
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Tag</TableHead>
                <TableHead className="w-24 text-right">Notes</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((t) => {
                const expanded = open === t.tag;
                return (
                  <Fragment key={t.tag}>
                    <TableRow>
                      <TableCell className="whitespace-normal">
                        <button
                          type="button"
                          className="flex items-center gap-1.5 text-left"
                          aria-expanded={expanded}
                          onClick={() => setOpen(expanded ? null : t.tag)}
                        >
                          {expanded ? (
                            <ChevronDownIcon className="size-4 text-muted-foreground" />
                          ) : (
                            <ChevronRightIcon className="size-4 text-muted-foreground" />
                          )}
                          <HashIcon className="size-3.5 text-muted-foreground" />
                          <span className="break-all font-medium">{t.tag}</span>
                        </button>
                      </TableCell>
                      <TableCell className="text-right tabular-nums">{t.count}</TableCell>
                      <TableCell>
                        <DropdownMenu>
                          <RowMenuTrigger label={`Actions for tag ${t.tag}`} />
                          <DropdownMenuContent align="end">
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "rename", tag: t.tag })}
                            >
                              <TextCursorInputIcon /> Rename…
                            </DropdownMenuItem>
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "merge", tag: t.tag })}
                            >
                              <MergeIcon /> Merge into…
                            </DropdownMenuItem>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem
                              variant="destructive"
                              onSelect={() => setDialog({ kind: "remove", tag: t.tag })}
                            >
                              <Trash2Icon /> Remove…
                            </DropdownMenuItem>
                          </DropdownMenuContent>
                        </DropdownMenu>
                      </TableCell>
                    </TableRow>
                    {expanded && (
                      <TableRow className="hover:bg-transparent">
                        <TableCell colSpan={3} className="bg-muted/30">
                          <TagNotes tag={t.tag} />
                        </TableCell>
                      </TableRow>
                    )}
                  </Fragment>
                );
              })}
            </TableBody>
          </Table>
        </ManagerState>

        <NameDialog
          open={dialog?.kind === "rename"}
          onOpenChange={close}
          title={`Rename #${target}`}
          description="Renaming onto a tag already in use merges them."
          initial={target}
          maxLength={51}
          submitText="Rename"
          pendingText="Renaming…"
          errorText="Could not rename the tag."
          onSubmit={(to) => rename(to, "Renamed")}
        />
        <NameDialog
          open={dialog?.kind === "merge"}
          onOpenChange={close}
          title={`Merge #${target} into…`}
          description={`Every #${target} becomes the tag you enter${
            all.length > 1 ? ` (e.g. #${all.find((x) => x.tag !== target)?.tag})` : ""
          }.`}
          maxLength={51}
          submitText="Merge"
          pendingText="Merging…"
          errorText="Could not merge the tag."
          onSubmit={(to) => rename(to, "Merged")}
        />
        <AlertDialog open={dialog?.kind === "remove"} onOpenChange={close}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>Remove #{target}?</AlertDialogTitle>
              <AlertDialogDescription>
                The “#” is dropped from #{target} in every note you can edit; the word stays as
                plain text. Each note gets a new version, so it can be restored.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <AlertDialogAction
                variant="destructive"
                disabled={rewrite.isPending}
                onClick={(e) => {
                  e.preventDefault();
                  const tag = target;
                  rewrite.mutate(
                    { from: tag },
                    {
                      onSuccess: (r) => {
                        setDialog(null);
                        if (open === tag) setOpen(null);
                        reportRewrite(r, `Removed #${tag}`);
                      },
                      onError: (err) => {
                        setDialog(null);
                        toast.error(apiErrorMessage(err, "Could not remove the tag."));
                      },
                    },
                  );
                }}
              >
                {rewrite.isPending ? "Removing…" : "Remove"}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </CardContent>
    </Card>
  );
}

/** The notes of one tag (and the tags under it), with "Load more". */
function TagNotes({ tag }: { tag: string }) {
  const q = useTagDocuments(tag, null);
  if (q.isPending) return <p className="text-muted-foreground text-sm">Loading…</p>;
  if (q.isError) {
    return (
      <p role="alert" className="text-destructive text-sm">
        {apiErrorMessage(q.error, "Could not load the notes.")}
      </p>
    );
  }
  const docs = q.data.pages.flatMap((p) => p.items ?? []);
  if (docs.length === 0) return <p className="text-muted-foreground text-sm">No notes.</p>;
  return (
    <ul className="flex flex-col gap-1">
      {docs.map((d) => (
        <li key={d.id} className="flex min-w-0 items-center gap-2 text-sm">
          <DocTypeIcon type={d.type} className="shrink-0 text-muted-foreground" />
          <Link
            to="/d/$docId"
            params={{ docId: String(d.id) }}
            className="truncate font-medium hover:underline"
          >
            {d.title || "Untitled"}
          </Link>
          <span className="truncate text-muted-foreground text-xs">
            {locationLabel({
              projectName: d.project_name,
              collectionName: d.collection_name,
              folder: d.folder,
            })}
          </span>
        </li>
      ))}
      {q.hasNextPage && (
        <li>
          <Button
            variant="ghost"
            size="sm"
            disabled={q.isFetchingNextPage}
            onClick={() => void q.fetchNextPage()}
          >
            {q.isFetchingNextPage ? "Loading…" : "Load more"}
          </Button>
        </li>
      )}
    </ul>
  );
}
