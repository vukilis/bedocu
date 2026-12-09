import { useNavigate } from "@tanstack/react-router";
import { ArchiveIcon } from "lucide-react";
import type { ReactNode } from "react";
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
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { useCategories } from "@/lib/api/categories";
import { useClientConfig } from "@/lib/api/config";
import { useArchiveDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import type { Document } from "@/lib/api/types";
import { documentPath } from "@/lib/doc-path";

/** Small ghost icon button with a tooltip title and an accessible label. */
export function IconButton({
  label,
  onClick,
  children,
  pressed,
  disabled,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
  pressed?: boolean;
  disabled?: boolean;
}) {
  return (
    <Button
      type="button"
      variant={pressed ? "secondary" : "ghost"}
      size="icon"
      className="size-8"
      title={label}
      aria-label={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
    >
      {children}
    </Button>
  );
}

/**
 * Copies the note's readable link (/docs/<category>/<folder>/<doc>, needs a
 * login) to the clipboard; /d/<id> until the categories are loaded.
 */
export function useCopyLink(doc: Pick<Document, "id" | "category_id" | "folder" | "slug">) {
  const config = useClientConfig();
  const categories = useCategories();
  return async () => {
    const base = config.data?.base_url ?? window.location.origin;
    const category = categories.data?.find((c) => c.id === doc.category_id);
    const path = category
      ? documentPath({ category: category.slug, folder: doc.folder, slug: doc.slug })
      : `/d/${doc.id}`;
    const url = base + path;
    try {
      await navigator.clipboard.writeText(url);
      toast.success("Link copied", { description: url });
    } catch {
      toast.error("Could not access the clipboard.", { description: url });
    }
  };
}

/** Archive confirmation; goes home once archived. Controlled, so a menu item can open it. */
export function ArchiveDialog({
  doc,
  open,
  onOpenChange,
  children,
}: {
  doc: Document;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  children?: ReactNode;
}) {
  const navigate = useNavigate();
  const archive = useArchiveDocument();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      {children && <AlertDialogTrigger asChild>{children}</AlertDialogTrigger>}
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Archive “{doc.title}”?</AlertDialogTitle>
          <AlertDialogDescription>
            The note moves to the archive. It can be restored from there.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            onClick={() =>
              archive.mutate(doc, {
                onSuccess: () => {
                  toast.success(`Archived “${doc.title}”`);
                  void navigate({ to: "/" });
                },
                onError: (err) => toast.error(apiErrorMessage(err, "Could not archive the note.")),
              })
            }
          >
            Archive
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/** Archive icon button with a confirmation. */
export function ArchiveButton({ doc }: { doc: Document }) {
  return (
    <ArchiveDialog doc={doc}>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="size-8"
        title="Archive note"
        aria-label="Archive note"
      >
        <ArchiveIcon />
      </Button>
    </ArchiveDialog>
  );
}
