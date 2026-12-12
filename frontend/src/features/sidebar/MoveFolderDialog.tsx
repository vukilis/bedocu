import { type FormEvent, useState } from "react";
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
import { LocationPicker } from "@/features/documents/LocationPicker";
import type { PickedLocation } from "@/features/documents/location";
import { useCollections, useMoveFolder } from "@/lib/api/collections";
import { useProjects } from "@/lib/api/projects";
import type { MoveFolderResponse, UserRef } from "@/lib/api/types";
import { moveErrorMessage } from "./document-dnd";
import { folderMoveProblem, joinFolder, lastSegment, parentFolder } from "./folder-move";

const stacked = {
  field: "flex flex-col gap-2",
  project: "w-full",
  collection: "w-full",
  folder: "w-full",
};

export interface MoveFolderDialogProps {
  projectId: number;
  collectionId: number;
  /** Path inside the collection, e.g. "api/v2". */
  folder: string;
  /** Another user editing a note in the folder (the server would answer 423). */
  editor: UserRef | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onMoved?: (res: MoveFolderResponse) => void;
}

/**
 * "Move to…" of a folder row: target project → collection → parent folder,
 * the keyboard and touch alternative to dragging the folder in the sidebar
 * (POST /collections/{id}/folders/move).
 */
export function MoveFolderDialog({ open, onOpenChange, ...rest }: MoveFolderDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {/* Remount on every open so the pickers start at the folder's place. */}
        {open && <MoveFolderForm {...rest} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function MoveFolderForm({
  projectId,
  collectionId,
  folder,
  editor,
  onMoved,
  onDone,
}: Omit<MoveFolderDialogProps, "open" | "onOpenChange"> & { onDone: () => void }) {
  const [loc, setLoc] = useState<PickedLocation>({
    project_id: projectId,
    collection_id: collectionId,
    folder: parentFolder(folder),
  });
  const projects = useProjects();
  const collections = useCollections(loc.project_id);
  const move = useMoveFolder();
  const name = lastSegment(folder);
  const target = projects.data?.find((p) => p.id === loc.project_id);
  const targetCollection = collections.data?.find((c) => c.id === loc.collection_id);
  const parent = joinFolder(loc.folder, "");
  const problem =
    loc.collection_id === null
      ? null
      : folderMoveProblem(
          { collectionId, folder },
          { collectionId: loc.collection_id, folder: parent },
        );
  const ready =
    targetCollection?.can_write === true &&
    loc.collection_id !== null &&
    problem === null &&
    !editor;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!ready || !target || loc.collection_id === null) return;
    move.mutate(
      {
        collectionId,
        projectId,
        folder,
        toCollectionId: loc.collection_id,
        toProjectId: target.id,
        parent,
      },
      {
        onSuccess: (res) => {
          const where = [target.name, targetCollection?.name, res.folder]
            .filter(Boolean)
            .join(" / ");
          toast.success(`Moved folder “${name}” to ${where}`);
          onMoved?.(res);
          onDone();
        },
      },
    );
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>Move folder “{name}”</DialogTitle>
        <DialogDescription>
          Choose a project, a collection and the folder to put it in (empty = the collection root).
          Everything inside moves with it.
        </DialogDescription>
      </DialogHeader>
      <LocationPicker
        value={loc}
        onChange={setLoc}
        classes={stacked}
        requireCollection
        folderLabel="Parent folder"
      />
      {problem === "self" && (
        <p className="text-muted-foreground text-sm" role="status">
          A folder can't be moved into itself.
        </p>
      )}
      {editor && (
        <p className="text-muted-foreground text-sm" role="status">
          {editor.username} is editing a note in this folder. Move it when they are done.
        </p>
      )}
      {move.isError && (
        <p className="text-destructive text-sm" role="alert">
          {moveErrorMessage(move.error, `Could not move “${name}”.`)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" disabled={!ready || move.isPending}>
          {move.isPending ? "Moving…" : "Move"}
        </Button>
      </DialogFooter>
    </form>
  );
}
