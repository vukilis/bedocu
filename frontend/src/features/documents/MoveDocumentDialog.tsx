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
import { useCollections } from "@/lib/api/collections";
import { useMoveDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import { useDocumentLock, useOtherEditor } from "@/lib/api/locks";
import { useProjects } from "@/lib/api/projects";
import type { DocumentSummary } from "@/lib/api/types";
import { LocationPicker } from "./LocationPicker";
import { canWriteAt, type PickedLocation, sameLocation } from "./location";

type MovableDocument = Pick<
  DocumentSummary,
  "id" | "title" | "version" | "project_id" | "collection_id" | "folder"
>;

const stacked = {
  field: "flex flex-col gap-2",
  project: "w-full",
  collection: "w-full",
  folder: "w-full",
};

/**
 * "Move to…": project + collection + folder picker for one note, the keyboard and touch
 * alternative to dragging it in the sidebar. Sends no content
 * (POST /documents/{id}/move), like the drag and drop.
 */
export function MoveDocumentDialog({
  doc,
  open,
  onOpenChange,
}: {
  doc: MovableDocument;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {/* Remount on every open so the pickers start at the note's place. */}
        {open && <MoveForm doc={doc} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function MoveForm({ doc, onDone }: { doc: MovableDocument; onDone: () => void }) {
  const here: PickedLocation = {
    project_id: doc.project_id,
    collection_id: doc.collection_id,
    folder: doc.folder,
  };
  const [loc, setLoc] = useState(here);
  const projects = useProjects();
  const move = useMoveDocument();
  // Moving a note someone else is editing is refused (423): ask up front.
  const editor = useOtherEditor(useDocumentLock(doc.id, true).data?.user);
  const title = doc.title || "Untitled";
  const target = projects.data?.find((c) => c.id === loc.project_id);
  const collections = useCollections(loc.project_id);
  const writable = canWriteAt(target, collections.data, loc.collection_id);
  // The server slugifies the folder; compare loosely so an unchanged place is caught.
  const unchanged = sameLocation(loc, here);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (unchanged || !target || !writable || editor) return;
    move.mutate(
      {
        id: doc.id,
        version: doc.version,
        project_id: target.id,
        collection_id: loc.collection_id,
        folder: loc.collection_id === null ? "" : loc.folder.trim(),
      },
      {
        onSuccess: (moved) => {
          toast.success(`Moved “${title}” to ${target.name}${moved.dir ? ` / ${moved.dir}` : ""}`);
          onDone();
        },
      },
    );
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>Move “{title}”</DialogTitle>
        <DialogDescription>
          Choose a project, then a collection and folder or the project root. Attachment links are
          updated.
        </DialogDescription>
      </DialogHeader>
      <LocationPicker value={loc} onChange={setLoc} classes={stacked} />
      {editor && (
        <p className="text-muted-foreground text-sm" role="status">
          {editor.username} is editing this note. Move it when they are done.
        </p>
      )}
      {move.isError && !editor && (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(move.error, `Could not move “${title}”.`)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" disabled={unchanged || !writable || !!editor || move.isPending}>
          {move.isPending ? "Moving…" : "Move"}
        </Button>
      </DialogFooter>
    </form>
  );
}
