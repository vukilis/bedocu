import { Link } from "@tanstack/react-router";
import MoreHorizontalIcon from "lucide-react/icons/ellipsis";
import FilePlusIcon from "lucide-react/icons/file-plus";
import FolderInputIcon from "lucide-react/icons/folder-input";
import FolderPlusIcon from "lucide-react/icons/folder-plus";
import LayoutTemplateIcon from "lucide-react/icons/layout-template";
import PencilIcon from "lucide-react/icons/pencil";
import PlusIcon from "lucide-react/icons/plus";
import SettingsIcon from "lucide-react/icons/settings";
import Trash2Icon from "lucide-react/icons/trash-2";
import { lazy, type ReactNode, Suspense, useId, useRef, useState } from "react";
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
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Label } from "@/components/ui/label";
import { ProjectSelect } from "@/features/documents/ProjectSelect";
import { NewFromTemplateDialog } from "@/features/templates/lazy";
import { useDeleteCollection, useMoveCollection } from "@/lib/api/collections";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Collection, MoveFolderResponse, UserRef } from "@/lib/api/types";
import { moveErrorMessage } from "./document-dnd";

const LocationSettingsSheet = lazy(() =>
  import("./LocationSettingsSheet").then((m) => ({ default: m.LocationSettingsSheet })),
);

const MoveFolderDialog = lazy(() =>
  import("./MoveFolderDialog").then((m) => ({ default: m.MoveFolderDialog })),
);

/** "⋯" button of a sidebar row; stands out from the row's own hover color. */
function RowMenuTrigger({ label }: { label: string }) {
  return (
    <DropdownMenuTrigger asChild>
      <Button
        variant="ghost"
        size="icon-xs"
        className="text-muted-foreground hover:bg-sidebar-border hover:text-sidebar-foreground data-[state=open]:bg-sidebar-border data-[state=open]:text-sidebar-foreground dark:hover:bg-sidebar-border"
        aria-label={label}
        onClick={(e) => e.stopPropagation()}
      >
        <MoreHorizontalIcon />
      </Button>
    </DropdownMenuTrigger>
  );
}

/**
 * A row menu whose items can start an inline input (rename, new folder):
 * `later(fn)` runs fn once the menu has let go of focus, since an input
 * focused while the menu still traps focus would lose it at once.
 */
function RowMenu({
  label,
  children,
}: {
  label: string;
  children: (later: (fn: () => void) => void) => ReactNode;
}) {
  const pending = useRef<(() => void) | null>(null);
  return (
    <DropdownMenu>
      <RowMenuTrigger label={label} />
      <DropdownMenuContent
        align="end"
        onCloseAutoFocus={(e) => {
          const run = pending.current;
          if (!run) return;
          pending.current = null;
          e.preventDefault();
          run();
        }}
      >
        {children((fn) => {
          pending.current = fn;
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** "New" submenu: Note (a link to /new), From template… (a dialog) and an inline folder item. */
function NewSubmenu({
  search,
  folderText,
  onNewFolder,
  onFromTemplate,
}: {
  search: { project: number; collection: number; folder?: string };
  folderText: string;
  onNewFolder: () => void;
  onFromTemplate: () => void;
}) {
  return (
    <DropdownMenuSub>
      <DropdownMenuSubTrigger>
        <PlusIcon /> New
      </DropdownMenuSubTrigger>
      <DropdownMenuSubContent>
        <DropdownMenuItem asChild>
          <Link to="/new" search={search}>
            <FilePlusIcon /> Note
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onFromTemplate}>
          <LayoutTemplateIcon /> From template…
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onNewFolder}>
          <FolderPlusIcon /> {folderText}
        </DropdownMenuItem>
      </DropdownMenuSubContent>
    </DropdownMenuSub>
  );
}

/**
 * "⋯" menu of a collection row: New → Note / Folder (write access inside
 * the collection), Rename (inline: onRename puts the row in edit mode),
 * Move to project…, Delete (write access to the project root), and
 * Settings… (the side panel: appearance for root writers, permissions for
 * the owner and admins). New folder shows an input row (onNewFolder).
 */
export function CollectionActionsMenu({
  collection,
  canWrite,
  canManage,
  canManagePermissions,
  onRename,
  onNewFolder,
}: {
  collection: Collection;
  /** Effective write access inside the collection. */
  canWrite: boolean;
  /** Write access to the project root: rename, move, delete, appearance. */
  canManage: boolean;
  /** Project owner or admin: the Permissions tab. */
  canManagePermissions: boolean;
  onRename: () => void;
  onNewFolder: () => void;
}) {
  const [dialog, setDialog] = useState<"move" | "delete" | "template" | "settings" | null>(null);
  const close = (o: boolean) => {
    if (!o) setDialog(null);
  };
  return (
    <>
      <RowMenu label={`Actions for collection ${collection.name}`}>
        {(later) => (
          <>
            {canWrite && (
              <NewSubmenu
                search={{ project: collection.project_id, collection: collection.id }}
                folderText="Folder"
                onNewFolder={() => later(onNewFolder)}
                onFromTemplate={() => setDialog("template")}
              />
            )}
            {canWrite && (canManage || canManagePermissions) && <DropdownMenuSeparator />}
            {canManage && (
              <>
                <DropdownMenuItem onSelect={() => later(onRename)}>
                  <PencilIcon /> Rename
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => setDialog("move")}>
                  <FolderInputIcon /> Move to project…
                </DropdownMenuItem>
              </>
            )}
            {(canManage || canManagePermissions) && (
              <DropdownMenuItem onSelect={() => setDialog("settings")}>
                <SettingsIcon /> Settings…
              </DropdownMenuItem>
            )}
            {canManage && (
              <DropdownMenuItem variant="destructive" onSelect={() => setDialog("delete")}>
                <Trash2Icon /> Delete
              </DropdownMenuItem>
            )}
          </>
        )}
      </RowMenu>
      {dialog === "settings" && (
        <Suspense fallback={null}>
          <LocationSettingsSheet
            projectId={collection.project_id}
            collectionId={collection.id}
            open
            onOpenChange={close}
          />
        </Suspense>
      )}
      {dialog === "move" && (
        <MoveCollectionDialog collection={collection} open onOpenChange={close} />
      )}
      <DeleteCollectionDialog
        collection={collection}
        open={dialog === "delete"}
        onOpenChange={close}
      />
      <NewFromTemplateDialog
        open={dialog === "template"}
        onOpenChange={close}
        location={{ project: collection.project_id, collection: collection.id }}
      />
    </>
  );
}

/**
 * "⋯" menu of a folder row (write access): New → Note / Subfolder, Rename
 * (inline), Move to… (a lazy dialog; disabled while another user edits a
 * note in the folder).
 */
export function FolderActionsMenu({
  projectId,
  collectionId,
  folder,
  editor,
  onRename,
  onNewFolder,
  onMoved,
}: {
  projectId: number;
  collectionId: number;
  folder: string;
  editor: UserRef | null;
  onRename: () => void;
  onNewFolder: () => void;
  onMoved?: (res: MoveFolderResponse) => void;
}) {
  const [moving, setMoving] = useState(false);
  const [fromTemplate, setFromTemplate] = useState(false);
  return (
    <>
      <RowMenu label={`Actions for folder ${folder}`}>
        {(later) => (
          <>
            <NewSubmenu
              search={{ project: projectId, collection: collectionId, folder }}
              folderText="Subfolder"
              onNewFolder={() => later(onNewFolder)}
              onFromTemplate={() => setFromTemplate(true)}
            />
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => later(onRename)}>
              <PencilIcon /> Rename
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => setMoving(true)} disabled={!!editor}>
              <FolderInputIcon /> {editor ? `Move to… (${editor.username} is editing)` : "Move to…"}
            </DropdownMenuItem>
          </>
        )}
      </RowMenu>
      <NewFromTemplateDialog
        open={fromTemplate}
        onOpenChange={setFromTemplate}
        location={{ project: projectId, collection: collectionId, folder }}
      />
      {moving && (
        <Suspense fallback={null}>
          <MoveFolderDialog
            projectId={projectId}
            collectionId={collectionId}
            folder={folder}
            editor={editor}
            open
            onOpenChange={setMoving}
            onMoved={onMoved}
          />
        </Suspense>
      )}
    </>
  );
}

/** Moves a collection, with all its notes, to another project. */
export function MoveCollectionDialog({
  collection,
  open,
  onOpenChange,
}: {
  collection: Collection;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const id = useId();
  const [projectId, setProjectId] = useState<number>(collection.project_id);
  const move = useMoveCollection();
  const unchanged = projectId === collection.project_id;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (unchanged) return;
            move.mutate(
              { id: collection.id, projectId, fromProjectId: collection.project_id },
              {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Moved collection “${collection.name}”`);
                },
                onError: (err) =>
                  toast.error(moveErrorMessage(err, `Could not move “${collection.name}”.`)),
              },
            );
          }}
        >
          <DialogHeader>
            <DialogTitle>Move “{collection.name}”</DialogTitle>
            <DialogDescription>
              The collection moves with all its folders and notes, archived ones included.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor={id}>Project</Label>
            <ProjectSelect id={id} value={projectId} onChange={setProjectId} className="w-full" />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={unchanged || move.isPending}>
              Move
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function DeleteCollectionDialog({
  collection,
  open,
  onOpenChange,
}: {
  collection: Collection;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const del = useDeleteCollection();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete collection “{collection.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Only empty collections can be deleted. This cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault(); // keep the dialog open until the request finishes
              del.mutate(
                { id: collection.id, projectId: collection.project_id },
                {
                  onSuccess: () => {
                    onOpenChange(false);
                    toast.success(`Deleted collection “${collection.name}”`);
                  },
                  onError: (err) => {
                    onOpenChange(false);
                    toast.error(apiErrorMessage(err, "Could not delete the collection."));
                  },
                },
              );
            }}
          >
            Delete
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
