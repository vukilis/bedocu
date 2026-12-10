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
import { apiErrorMessage } from "@/lib/api/errors";
import { useCreateProject } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";

export interface CreateProjectDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated?: (c: Project) => void;
}

/** Dialog with a single name field; creates a project owned by the current user. */
export function CreateProjectDialog({ open, onOpenChange, onCreated }: CreateProjectDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        {/* Remount the form on every open so the field and error start empty. */}
        {open && (
          <CreateProjectForm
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

function CreateProjectForm({ onDone }: { onDone: (c: Project) => void }) {
  const id = useId();
  const [name, setName] = useState("");
  const create = useCreateProject();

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
        <DialogTitle>New project</DialogTitle>
        <DialogDescription>
          Projects are private to you until an admin shares them.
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
            {apiErrorMessage(create.error, "Could not create the project.")}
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
