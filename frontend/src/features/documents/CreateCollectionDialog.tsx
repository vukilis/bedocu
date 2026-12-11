import { type FormEvent, useId, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useCreateCollection } from "@/lib/api/collections";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Collection } from "@/lib/api/types";

/** Dialog with a single name field; creates a collection in projectId (write access). */
export function CreateCollectionDialog({
  projectId,
  open,
  onOpenChange,
  onCreated,
}: {
  projectId: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated?: (c: Collection) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        {/* Remount the form on every open so the field and error start empty. */}
        {open && (
          <CreateCollectionForm
            projectId={projectId}
            onDone={(c) => {
              onOpenChange(false);
              onCreated?.(c);
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function CreateCollectionForm({
  projectId,
  onDone,
}: {
  projectId: number;
  onDone: (c: Collection) => void;
}) {
  const id = useId();
  const [name, setName] = useState("");
  const create = useCreateCollection();

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    e.stopPropagation(); // the dialog may sit inside another form (/new, move dialogs)
    const trimmed = name.trim();
    if (!trimmed) return;
    create.mutate({ projectId, name: trimmed }, { onSuccess: onDone });
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <DialogHeader>
        <DialogTitle>New collection</DialogTitle>
        <DialogDescription>Collections group a project's folders and notes.</DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>Name</Label>
        <Input
          id={id}
          value={name}
          maxLength={100}
          autoFocus
          aria-invalid={create.isError || undefined}
          onChange={(e) => {
            setName(e.target.value);
            if (create.isError) create.reset();
          }}
        />
        {create.isError && (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(create.error, "Could not create the collection.")}
          </p>
        )}
      </div>
      <DialogFooter>
        <Button type="submit" disabled={!name.trim() || create.isPending}>
          {create.isPending ? "Creating…" : "Create"}
        </Button>
      </DialogFooter>
    </form>
  );
}
