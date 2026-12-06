import { MoreHorizontalIcon, PencilIcon, Trash2Icon } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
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
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useDeleteCategory, useRenameCategory } from "@/lib/api/categories";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Category } from "@/lib/api/types";

/** "⋯" menu with Rename / Delete for a category. Renders nothing unless the user can manage it. */
export function CategoryActionsMenu({ category }: { category: Category }) {
  const [dialog, setDialog] = useState<"rename" | "delete" | null>(null);
  if (!category.can_manage) return null;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={`Actions for ${category.name}`}
            onClick={(e) => e.stopPropagation()}
          >
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => setDialog("rename")}>
            <PencilIcon /> Rename
          </DropdownMenuItem>
          <DropdownMenuItem variant="destructive" onSelect={() => setDialog("delete")}>
            <Trash2Icon /> Delete
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <Dialog open={dialog === "rename"} onOpenChange={(o) => setDialog(o ? "rename" : null)}>
        <DialogContent className="sm:max-w-sm">
          {dialog === "rename" && <RenameForm category={category} onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>

      <DeleteDialog
        category={category}
        open={dialog === "delete"}
        onOpenChange={(o) => setDialog(o ? "delete" : null)}
      />
    </>
  );
}

function RenameForm({ category, onDone }: { category: Category; onDone: () => void }) {
  const id = useId();
  const [name, setName] = useState(category.name);
  const rename = useRenameCategory();

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    e.stopPropagation();
    const trimmed = name.trim();
    if (!trimmed || trimmed === category.name) return onDone();
    rename.mutate({ id: category.id, name: trimmed }, { onSuccess: onDone });
  }

  return (
    <form className="flex flex-col gap-4" onSubmit={onSubmit}>
      <DialogHeader>
        <DialogTitle>Rename category</DialogTitle>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>Name</Label>
        <Input
          id={id}
          value={name}
          maxLength={100}
          autoFocus
          aria-invalid={rename.isError || undefined}
          onChange={(e) => {
            setName(e.target.value);
            if (rename.isError) rename.reset();
          }}
        />
        {rename.isError && (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(rename.error, "Could not rename the category.")}
          </p>
        )}
      </div>
      <DialogFooter>
        <Button type="submit" disabled={!name.trim() || rename.isPending}>
          {rename.isPending ? "Saving…" : "Rename"}
        </Button>
      </DialogFooter>
    </form>
  );
}

function DeleteDialog({
  category,
  open,
  onOpenChange,
}: {
  category: Category;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const del = useDeleteCategory();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{category.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Only empty categories can be deleted. This cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault(); // keep the dialog open until the request finishes
              del.mutate(category.id, {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Deleted “${category.name}”`);
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not delete the category."));
                },
              });
            }}
          >
            Delete
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
