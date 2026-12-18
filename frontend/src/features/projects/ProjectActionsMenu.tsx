import { Link } from "@tanstack/react-router";
import MoreHorizontalIcon from "lucide-react/icons/ellipsis";
import FilePlusIcon from "lucide-react/icons/file-plus";
import LayersIcon from "lucide-react/icons/layers";
import LayoutTemplateIcon from "lucide-react/icons/layout-template";
import PencilIcon from "lucide-react/icons/pencil";
import PlusIcon from "lucide-react/icons/plus";
import SettingsIcon from "lucide-react/icons/settings";
import Trash2Icon from "lucide-react/icons/trash-2";
import { lazy, Suspense, useRef, useState } from "react";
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
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { NewFromTemplateDialog } from "@/features/templates/lazy";
import { apiErrorMessage } from "@/lib/api/errors";
import { useDeleteProject } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";

const LocationSettingsSheet = lazy(() =>
  import("@/features/sidebar/LocationSettingsSheet").then((m) => ({
    default: m.LocationSettingsSheet,
  })),
);

/**
 * "⋯" menu of a project row: New → Note / Collection (write access), and
 * Rename / Settings… (side panel: appearance, permissions) / Delete (owner
 * or admin). Renders nothing if the user can do
 * neither. Rename and New collection are inline: onRename puts the row in
 * edit mode, onNewCollection shows an input row for the new collection.
 */
export function ProjectActionsMenu({
  project,
  onRename,
  onNewCollection,
}: {
  project: Project;
  onRename: () => void;
  onNewCollection: () => void;
}) {
  const [dialog, setDialog] = useState<"delete" | "template" | "settings" | null>(null);
  // Set by Rename / New collection: the row shows its input after the menu
  // closes (an input focused while the menu still traps focus would lose it).
  const pending = useRef<(() => void) | null>(null);
  if (!project.can_rename && !project.can_manage && !project.can_write) return null;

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
            aria-label={`Actions for ${project.name}`}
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
            const run = pending.current;
            if (!run) return;
            pending.current = null;
            e.preventDefault();
            run();
          }}
        >
          {project.can_write && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <PlusIcon /> New
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuItem asChild>
                  <Link to="/new" search={{ project: project.id }}>
                    <FilePlusIcon /> Note
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => setDialog("template")}>
                  <LayoutTemplateIcon /> From template…
                </DropdownMenuItem>
                <DropdownMenuItem
                  onSelect={() => {
                    pending.current = onNewCollection;
                  }}
                >
                  <LayersIcon /> Collection
                </DropdownMenuItem>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
          {project.can_write && (project.can_manage || project.can_rename) && (
            <DropdownMenuSeparator />
          )}
          {project.can_rename && (
            <DropdownMenuItem
              onSelect={() => {
                pending.current = onRename;
              }}
            >
              <PencilIcon /> Rename
            </DropdownMenuItem>
          )}
          {(project.can_manage || project.can_rename) && (
            <DropdownMenuItem onSelect={() => setDialog("settings")}>
              <SettingsIcon /> Settings…
            </DropdownMenuItem>
          )}
          {project.can_rename && (
            <DropdownMenuItem variant="destructive" onSelect={() => setDialog("delete")}>
              <Trash2Icon /> Delete
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      <NewFromTemplateDialog
        open={dialog === "template"}
        onOpenChange={(o) => setDialog(o ? "template" : null)}
        location={{ project: project.id }}
      />
      {dialog === "settings" && (
        <Suspense fallback={null}>
          <LocationSettingsSheet
            projectId={project.id}
            open
            onOpenChange={(o) => setDialog(o ? "settings" : null)}
          />
        </Suspense>
      )}
      <DeleteProjectDialog
        project={project}
        open={dialog === "delete"}
        onOpenChange={(o) => setDialog(o ? "delete" : null)}
      />
    </>
  );
}

export function DeleteProjectDialog({
  project,
  open,
  onOpenChange,
}: {
  project: Project;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const del = useDeleteProject();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{project.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Only empty projects can be deleted. This cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault(); // keep the dialog open until the request finishes
              del.mutate(project.id, {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Deleted “${project.name}”`);
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not delete the project."));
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
