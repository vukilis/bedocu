import { Link } from "@tanstack/react-router";
import {
  ArchiveIcon,
  BellIcon,
  BellRingIcon,
  Columns2Icon,
  CopyPlusIcon,
  EllipsisVerticalIcon,
  FileCodeIcon,
  FileDownIcon,
  FileTextIcon,
  HistoryIcon,
  LayoutTemplateIcon,
  Link2Icon,
  PackageIcon,
  PresentationIcon,
  PrinterIcon,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { TemplatizeNoteDialog } from "@/features/templates/lazy";
import { apiErrorMessage } from "@/lib/api/errors";
import { useProjects } from "@/lib/api/projects";
import { useBacklinks, useSetSubscription, useSubscription } from "@/lib/api/refs";
import type { DocType, Document } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { ArchiveDialog } from "./DocumentActions";
import { documentLink } from "./links";

/** Placeholder for an option whose feature doesn't exist yet: listed, disabled. */
function Soon() {
  return <DropdownMenuShortcut>Soon</DropdownMenuShortcut>;
}

/**
 * "More options" (⋮) of a note, in the read view and the editor. Lists the
 * note-level actions; on phones it also holds the icons the header hides
 * there (linked from, version history, archive), so only Share and Viewers
 * stay outside. Nothing opens to the side on a phone: Export is listed inline
 * and "Linked from" opens a bottom sheet.
 */
export function DocumentMenu({
  doc,
  onHistory,
  canArchive,
  canTemplatize = false,
  current,
  backlinks = false,
}: {
  doc: Document;
  onHistory: () => void;
  canArchive: boolean;
  /** Write access at the note's location and its project root: "Templatize" saves it as a template. */
  canTemplatize?: boolean;
  /** The editor's unsaved title, content and type, used by Templatize instead of the saved ones. */
  current?: { title: string; content: string; type: DocType };
  /** List "Linked from" on phones (the read view shows it as a button on md+). */
  backlinks?: boolean;
}) {
  const [archiveOpen, setArchiveOpen] = useState(false);
  const [backlinksOpen, setBacklinksOpen] = useState(false);
  const [templatizeOpen, setTemplatizeOpen] = useState(false);
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const sub = useSubscription(doc.id);
  const setSub = useSetSubscription(doc.id);
  const following = sub.data?.subscribed ?? false;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-8"
            title="More options"
            aria-label="More options"
          >
            <EllipsisVerticalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56">
          <DropdownMenuItem disabled>
            <CopyPlusIcon />
            Duplicate
            <Soon />
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={sub.isPending || setSub.isPending}
            onSelect={() =>
              setSub.mutate(!following, {
                onSuccess: (r) =>
                  toast.success(r.subscribed ? "You will be notified of changes" : "Unfollowed"),
                onError: (err) =>
                  toast.error(apiErrorMessage(err, "Could not change the subscription.")),
              })
            }
          >
            {following ? <BellRingIcon /> : <BellIcon />}
            {following ? "Unsubscribe" : "Subscribe"}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={!canTemplatize}
            onSelect={() => setTemplatizeOpen(true)}
            title={canTemplatize ? "Save this note as a template" : undefined}
          >
            <LayoutTemplateIcon />
            Templatize
          </DropdownMenuItem>
          <DropdownMenuItem disabled>
            <Columns2Icon />
            Split view
            <Soon />
          </DropdownMenuItem>
          <DropdownMenuItem disabled>
            <PresentationIcon />
            Present
            <Soon />
          </DropdownMenuItem>
          {/* A submenu would open off-screen on a phone: list the formats inline there. */}
          {desktop ? (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <FileDownIcon />
                Export
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent className="w-44">
                <ExportItems />
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          ) : (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuLabel className="flex items-center gap-2 font-normal text-muted-foreground text-xs">
                <FileDownIcon className="size-4" />
                Export
              </DropdownMenuLabel>
              <ExportItems inset />
            </>
          )}
          {/* Phones: the header icons that don't fit. */}
          <DropdownMenuSeparator className="md:hidden" />
          {backlinks && <BacklinksItem docId={doc.id} onOpen={() => setBacklinksOpen(true)} />}
          <DropdownMenuItem className="md:hidden" onSelect={onHistory}>
            <HistoryIcon />
            Version history
          </DropdownMenuItem>
          {canArchive && (
            <DropdownMenuItem
              className="md:hidden"
              variant="destructive"
              onSelect={() => setArchiveOpen(true)}
            >
              <ArchiveIcon />
              Archive
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {canTemplatize && (
        <TemplatizeNoteDialog
          open={templatizeOpen}
          onOpenChange={setTemplatizeOpen}
          doc={{
            project_id: doc.project_id,
            collection_id: doc.collection_id,
            dir: doc.dir,
            ...(current ?? doc),
          }}
        />
      )}
      {canArchive && <ArchiveDialog doc={doc} open={archiveOpen} onOpenChange={setArchiveOpen} />}
      {backlinks && (
        <BacklinksSheet docId={doc.id} open={backlinksOpen} onOpenChange={setBacklinksOpen} />
      )}
    </>
  );
}

function ExportItems({ inset }: { inset?: boolean }) {
  return (
    <>
      <DropdownMenuItem inset={inset} disabled>
        <FileTextIcon />
        Markdown
        <Soon />
      </DropdownMenuItem>
      <DropdownMenuItem inset={inset} disabled>
        <FileCodeIcon />
        HTML
        <Soon />
      </DropdownMenuItem>
      <DropdownMenuItem inset={inset} disabled>
        <PackageIcon />
        TextBundle
        <Soon />
      </DropdownMenuItem>
      <DropdownMenuItem inset={inset} disabled>
        <PrinterIcon />
        Print
        <Soon />
      </DropdownMenuItem>
    </>
  );
}

/** "Linked from" (phones only; md+ has the header button). Hidden while no note links here. */
function BacklinksItem({ docId, onOpen }: { docId: number; onOpen: () => void }) {
  const count = useBacklinks(docId).data?.length ?? 0;
  if (count === 0) return null;
  return (
    <DropdownMenuItem className="md:hidden" onSelect={onOpen}>
      <Link2Icon />
      Linked from
      <span className="ml-auto text-muted-foreground text-xs tabular-nums">{count}</span>
    </DropdownMenuItem>
  );
}

/**
 * The notes that link here, in a bottom sheet: a submenu or popover would
 * not fit beside the menu on a phone.
 */
function BacklinksSheet({
  docId,
  open,
  onOpenChange,
}: {
  docId: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const backlinks = useBacklinks(docId).data ?? [];
  const projects = useProjects().data;
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="bottom" className="max-h-[80dvh] gap-0 rounded-t-lg">
        <SheetHeader className="border-b">
          <SheetTitle>Linked from</SheetTitle>
          <SheetDescription>
            {backlinks.length} {backlinks.length === 1 ? "note links" : "notes link"} here
          </SheetDescription>
        </SheetHeader>
        <ul className="min-h-0 flex-1 overflow-y-auto p-2 pb-[max(0.5rem,env(safe-area-inset-bottom))]">
          {backlinks.map((b) => {
            const cat = projects?.find((c) => c.id === b.project_id);
            if (!cat) return null;
            return (
              <li key={b.id}>
                <Link
                  {...documentLink(b, cat.slug)}
                  onClick={() => onOpenChange(false)}
                  className="block rounded-md px-3 py-2.5 outline-none hover:bg-accent focus-visible:bg-accent"
                >
                  <span className="block break-words font-medium text-sm">
                    {b.title || "Untitled"}
                  </span>
                  <span className="block break-words text-muted-foreground text-xs">
                    {locationLabel({
                      projectName: cat.name,
                      collectionName: b.collection_name,
                      folder: b.folder,
                    })}
                  </span>
                </Link>
              </li>
            );
          })}
        </ul>
      </SheetContent>
    </Sheet>
  );
}
