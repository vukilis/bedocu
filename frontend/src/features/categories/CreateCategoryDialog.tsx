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
import { useCreateCategory } from "@/lib/api/categories";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Category } from "@/lib/api/types";

export interface CreateCategoryDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated?: (c: Category) => void;
}

/** Dialog with a single name field; creates a category owned by the current user. */
export function CreateCategoryDialog({ open, onOpenChange, onCreated }: CreateCategoryDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        {/* Remount the form on every open so the field and error start empty. */}
        {open && (
          <CreateCategoryForm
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

function CreateCategoryForm({ onDone }: { onDone: (c: Category) => void }) {
  const id = useId();
  const [name, setName] = useState("");
  const create = useCreateCategory();

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    e.stopPropagation(); // the dialog may sit inside another form (/new)
    const trimmed = name.trim();
    if (!trimmed) return;
    create.mutate({ name: trimmed }, { onSuccess: onDone });
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <DialogHeader>
        <DialogTitle>New category</DialogTitle>
        <DialogDescription>
          Categories are private to you until an admin shares them.
        </DialogDescription>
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
            {apiErrorMessage(create.error, "Could not create the category.")}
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
