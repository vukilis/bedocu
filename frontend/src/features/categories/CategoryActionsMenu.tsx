import { MoreHorizontalIcon, PencilIcon, Trash2Icon } from "lucide-react";
import { useRef, useState } from "react";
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
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useDeleteCategory } from "@/lib/api/categories";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Category } from "@/lib/api/types";

/**
 * "⋯" menu with Rename / Delete for a category. Renders nothing unless the
 * user can manage it. Rename is inline: onRename puts the row in edit mode.
 */
export function CategoryActionsMenu({
  category,
  onRename,
}: {
  category: Category;
  onRename: () => void;
}) {
  const [dialog, setDialog] = useState<"delete" | null>(null);
  // Set by Rename: the row switches to its input after the menu closes.
  const renaming = useRef(false);
  if (!category.can_manage) return null;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            // The row already uses the accent color on hover, so the button needs a
            // stronger shade to stand out; keep it while the menu is open.
            className="text-muted-foreground hover:bg-sidebar-border hover:text-sidebar-foreground data-[state=open]:bg-sidebar-border data-[state=open]:text-sidebar-foreground dark:hover:bg-sidebar-border"
            aria-label={`Actions for ${category.name}`}
            onClick={(e) => e.stopPropagation()}
          >
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          // Start renaming only once the menu has let go of focus: an input
          // focused while the menu still traps focus would lose it at once.
          onCloseAutoFocus={(e) => {
            if (!renaming.current) return;
            renaming.current = false;
            e.preventDefault();
            onRename();
          }}
        >
          <DropdownMenuItem
            onSelect={() => {
              renaming.current = true;
            }}
          >
            <PencilIcon /> Rename
          </DropdownMenuItem>
          <DropdownMenuItem variant="destructive" onSelect={() => setDialog("delete")}>
            <Trash2Icon /> Delete
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <DeleteDialog
        category={category}
        open={dialog === "delete"}
        onOpenChange={(o) => setDialog(o ? "delete" : null)}
      />
    </>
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
