import { type FormEvent, useId, useState } from "react";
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
import { Label } from "@/components/ui/label";
import { useCategories } from "@/lib/api/categories";
import { useMoveDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import { useDocumentLock, useOtherEditor } from "@/lib/api/locks";
import type { DocumentSummary } from "@/lib/api/types";
import { CategorySelect } from "./CategorySelect";
import { FolderInput } from "./FolderInput";

type MovableDocument = Pick<DocumentSummary, "id" | "title" | "version" | "category_id" | "folder">;

/**
 * "Move to…": category + folder picker for one note, the keyboard and touch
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
  const categoryId = useId();
  const folderId = useId();
  const [category, setCategory] = useState(doc.category_id);
  const [folder, setFolder] = useState(doc.folder);
  const categories = useCategories();
  const move = useMoveDocument();
  // Moving a note someone else is editing is refused (423): ask up front.
  const editor = useOtherEditor(useDocumentLock(doc.id, true).data?.user);
  const title = doc.title || "Untitled";
  const target = categories.data?.find((c) => c.id === category);
  // The server slugifies the folder; compare loosely so an unchanged place is caught.
  const unchanged =
    category === doc.category_id && folder.trim().replace(/^\/+|\/+$/g, "") === doc.folder;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (unchanged || !target?.can_write || editor) return;
    move.mutate(
      { id: doc.id, version: doc.version, category_id: category, folder: folder.trim() },
      {
        onSuccess: (moved) => {
          toast.success(
            `Moved “${title}” to ${target.name}${moved.folder ? ` / ${moved.folder}` : ""}`,
          );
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
          Choose a category and an optional folder. Attachment links are updated.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={categoryId}>Category</Label>
        <CategorySelect
          id={categoryId}
          value={category}
          onChange={(id) => {
            setCategory(id);
            // Folders belong to one category: start at the new one's root.
            if (id !== category) setFolder("");
          }}
        />
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={folderId}>Folder</Label>
        <FolderInput
          id={folderId}
          categoryId={category}
          value={folder}
          onChange={setFolder}
          className="w-full"
        />
      </div>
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
        <Button
          type="submit"
          disabled={unchanged || !target?.can_write || !!editor || move.isPending}
        >
          {move.isPending ? "Moving…" : "Move"}
        </Button>
      </DialogFooter>
    </form>
  );
}
