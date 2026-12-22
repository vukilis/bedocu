import { Link, useNavigate } from "@tanstack/react-router";
import {
  ArchiveIcon,
  BellIcon,
  BellRingIcon,
  Columns2Icon,
  CopyPlusIcon,
  EllipsisVerticalIcon,
  HistoryIcon,
  LayoutTemplateIcon,
  Link2Icon,
  PresentationIcon,
} from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { TemplatizeNoteDialog } from "@/features/templates/lazy";
import { useDuplicateDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import { useProjects } from "@/lib/api/projects";
import { useBacklinks, useSetSubscription, useSubscription } from "@/lib/api/refs";
import type { DocType, Document } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
import { DocTypeIcon } from "./DocTypeBadge";
import { ArchiveDialog } from "./DocumentActions";
import { documentLink } from "./links";
import { PanelAction, PanelSeparator, PanelSheet } from "./PanelSheet";
import type { SplitViewMenu } from "./SplitPicker";

/**
 * "More options" (⋮) of a note, in the read view and the editor. Lists the
 * note-level actions; on phones it also holds the icons the header hides
 * there (linked from, version history, archive), so only Share, Viewers and
 * Export stay outside. Export has its own header icon (ExportMenu). On a phone the
 * menu is a bottom panel (PanelSheet) with touch-sized rows; "Linked from"
 * opens a second panel.
 */
export function DocumentMenu({
  doc,
  onHistory,
  canArchive,
  canTemplatize = false,
  current,
  backlinks = false,
  splitView,
  onPresent,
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
  /** "Split view" (read view only; absent = disabled, e.g. in the editor). */
  splitView?: SplitViewMenu;
  /** "Present": the note as full-screen slides (read view only; absent = disabled). */
  onPresent?: () => void;
}) {
  const [archiveOpen, setArchiveOpen] = useState(false);
  const [backlinksOpen, setBacklinksOpen] = useState(false);
  const [templatizeOpen, setTemplatizeOpen] = useState(false);
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const sub = useSubscription(doc.id);
  const setSub = useSetSubscription(doc.id);
  const following = sub.data?.subscribed ?? false;
  const [panelOpen, setPanelOpen] = useState(false);
  const backlinkCount = useBacklinks(doc.id, { enabled: backlinks }).data?.length ?? 0;
  const duplicate = useDuplicateDocument();
  const projects = useProjects().data;
  const navigate = useNavigate();
  const canDuplicate = doc.can_write && !duplicate.isPending;

  const runDuplicate = () =>
    duplicate.mutate(doc.id, {
      onSuccess: (copy) => {
        toast.success("Duplicated");
        const project = projects?.find((p) => p.id === copy.project_id);
        if (project) void navigate(documentLink(copy, project.slug));
      },
      onError: (err) => toast.error(apiErrorMessage(err, "Could not duplicate the note.")),
    });

  const toggleFollow = () =>
    setSub.mutate(!following, {
      onSuccess: (r) =>
        toast.success(r.subscribed ? "You will be notified of changes" : "Unfollowed"),
      onError: (err) => toast.error(apiErrorMessage(err, "Could not change the subscription.")),
    });

  const trigger = (
    <Button
      type="button"
      variant={!desktop && panelOpen ? "secondary" : "ghost"}
      size="icon"
      className="size-8"
      title="More options"
      aria-label="More options"
      onClick={desktop ? undefined : () => setPanelOpen(true)}
    >
      <EllipsisVerticalIcon />
    </Button>
  );

  const dialogs = (
    <>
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

  if (!desktop) {
    // Close the panel first, then run the action (a dialog or the next panel).
    const run = (fn: () => void) => () => {
      setPanelOpen(false);
      fn();
    };
    return (
      <>
        {trigger}
        <PanelSheet open={panelOpen} onOpenChange={setPanelOpen} title="More options">
          <PanelAction icon={<CopyPlusIcon />} disabled={!canDuplicate} onClick={run(runDuplicate)}>
            Duplicate
          </PanelAction>
          <PanelAction
            icon={following ? <BellRingIcon /> : <BellIcon />}
            disabled={sub.isPending || setSub.isPending}
            onClick={run(toggleFollow)}
          >
            {following ? "Unsubscribe" : "Subscribe"}
          </PanelAction>
          <PanelAction
            icon={<LayoutTemplateIcon />}
            disabled={!canTemplatize}
            onClick={run(() => setTemplatizeOpen(true))}
          >
            Templatize
          </PanelAction>
          <PanelAction
            icon={<Columns2Icon />}
            disabled={!splitView}
            onClick={splitView && run(splitView.onToggle)}
          >
            {splitView?.open ? "Close split view" : "Split view…"}
          </PanelAction>
          <PanelAction
            icon={<PresentationIcon />}
            disabled={!onPresent}
            onClick={onPresent && run(onPresent)}
          >
            Present
          </PanelAction>
          <PanelSeparator />
          {backlinks && backlinkCount > 0 && (
            <PanelAction
              icon={<Link2Icon />}
              trailing={backlinkCount}
              onClick={run(() => setBacklinksOpen(true))}
            >
              Linked from
            </PanelAction>
          )}
          <PanelAction icon={<HistoryIcon />} onClick={run(onHistory)}>
            Version history
          </PanelAction>
          {canArchive && (
            <PanelAction
              icon={<ArchiveIcon />}
              destructive
              onClick={run(() => setArchiveOpen(true))}
            >
              Archive
            </PanelAction>
          )}
        </PanelSheet>
        {dialogs}
      </>
    );
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56">
          <DropdownMenuItem
            disabled={!canDuplicate}
            onSelect={runDuplicate}
            title={doc.can_write ? "Copy this note into the same place" : undefined}
          >
            <CopyPlusIcon />
            Duplicate
          </DropdownMenuItem>
          <DropdownMenuItem disabled={sub.isPending || setSub.isPending} onSelect={toggleFollow}>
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
          <DropdownMenuItem
            disabled={!splitView}
            onSelect={splitView?.onToggle}
            title={
              splitView
                ? splitView.open
                  ? undefined
                  : "Open another note beside this one"
                : "Available in the read view"
            }
          >
            <Columns2Icon />
            {splitView?.open ? "Close split view" : "Split view…"}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={!onPresent}
            onSelect={onPresent}
            title={onPresent ? "Show the note as full-screen slides" : "Available in the read view"}
          >
            <PresentationIcon />
            Present
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {dialogs}
    </>
  );
}

/** The notes that link here, in a second bottom panel (phones). */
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
    <PanelSheet
      open={open}
      onOpenChange={onOpenChange}
      title="Linked from"
      description={`${backlinks.length} ${backlinks.length === 1 ? "note links" : "notes link"} here`}
    >
      <ul>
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
                <span className="flex items-center gap-2 break-words font-medium text-sm">
                  <DocTypeIcon type={b.type} className="shrink-0 text-muted-foreground" />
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
    </PanelSheet>
  );
}
