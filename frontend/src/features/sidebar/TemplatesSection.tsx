import { Link } from "@tanstack/react-router";
import ChevronRightIcon from "lucide-react/icons/chevron-right";
import MoreHorizontalIcon from "lucide-react/icons/ellipsis";
import FilePlusIcon from "lucide-react/icons/file-plus";
import LayoutTemplateIcon from "lucide-react/icons/layout-template";
import PencilIcon from "lucide-react/icons/pencil";
import PlusIcon from "lucide-react/icons/plus";
import TextCursorInputIcon from "lucide-react/icons/text-cursor-input";
import Trash2Icon from "lucide-react/icons/trash-2";
import { useEffect, useId, useRef, useState } from "react";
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
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { apiErrorMessage } from "@/lib/api/errors";
import { useDeleteTemplate, useTemplates, useUpdateTemplate } from "@/lib/api/templates";
import type { Template } from "@/lib/api/types";
import { loadJSON, saveJSON } from "@/lib/storage";
import { cn } from "@/lib/utils";
import { InlineRename } from "./InlineRename";

const OPEN_KEY = "sidebar-templates-open";

/** Templates grouped by scope: workspace first, then per project (server order kept). */
export function groupTemplates(
  items: readonly Template[],
): { key: string; label: string; items: Template[] }[] {
  const groups = new Map<string, { key: string; label: string; items: Template[] }>();
  for (const t of items) {
    const key = t.project_id === null ? "workspace" : `p${t.project_id}`;
    let g = groups.get(key);
    if (!g) {
      g = { key, label: t.project_id === null ? "Workspace" : t.project_name, items: [] };
      groups.set(key, g);
    }
    g.items.push(t);
  }
  return [...groups.values()].sort(
    (a, b) => Number(b.key === "workspace") - Number(a.key === "workspace"),
  );
}

const menuButton =
  "text-muted-foreground hover:bg-sidebar-border hover:text-sidebar-foreground data-[state=open]:bg-sidebar-border data-[state=open]:text-sidebar-foreground dark:hover:bg-sidebar-border";

/**
 * Collapsible "Templates" section below the projects: every template the
 * user can use, grouped by workspace / project. Loads only while open.
 */
export function TemplatesSection() {
  const listId = useId();
  const [open, setOpen] = useState(() => loadJSON(OPEN_KEY) === true);
  useEffect(() => saveJSON(OPEN_KEY, open), [open]);
  const templates = useTemplates({ enabled: open });

  return (
    <section aria-label="Templates" className="border-t px-2 py-2">
      <div className="group/tpl flex items-center rounded-md hover:bg-sidebar-accent has-focus-visible:bg-sidebar-accent">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={listId}
          onClick={() => setOpen((o) => !o)}
          className="flex h-(--sidebar-head) min-w-0 flex-1 items-center gap-1.5 rounded-md pl-1.5 text-left font-medium text-sm outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
        >
          <ChevronRightIcon
            aria-hidden="true"
            className={cn(
              "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
              open && "rotate-90",
            )}
          />
          <LayoutTemplateIcon
            className="size-4 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
          <span className="truncate">Templates</span>
        </button>
        <Button
          asChild
          variant="ghost"
          size="icon-xs"
          className={cn("mr-1", menuButton)}
          title="New template"
        >
          <Link to="/templates/new" aria-label="New template">
            <PlusIcon />
          </Link>
        </Button>
      </div>
      {open && (
        <div id={listId}>
          {templates.isPending ? (
            <div className="flex flex-col gap-1 py-1 pl-7" role="status" aria-label="Loading">
              <Skeleton className="h-4 w-3/4" />
              <Skeleton className="h-4 w-1/2" />
            </div>
          ) : templates.isError ? (
            <p className="py-1 pl-7 text-muted-foreground text-xs" role="alert">
              {apiErrorMessage(templates.error, "Could not load templates.")}
            </p>
          ) : templates.data.length === 0 ? (
            <p className="py-1 pl-7 text-muted-foreground text-xs">
              No templates yet.{" "}
              <Link to="/templates/new" className="underline underline-offset-2">
                Create one
              </Link>
            </p>
          ) : (
            groupTemplates(templates.data).map((g) => (
              <div key={g.key} className="mt-1">
                <p className="truncate px-2 pl-7 text-[0.7rem] text-muted-foreground uppercase tracking-wide">
                  {g.label}
                </p>
                <ul className="flex flex-col gap-(--sidebar-gap)">
                  {g.items.map((t) => (
                    <TemplateRow key={t.id} template={t} />
                  ))}
                </ul>
              </div>
            ))
          )}
        </div>
      )}
    </section>
  );
}

function TemplateRow({ template: t }: { template: Template }) {
  const [renaming, setRenaming] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const update = useUpdateTemplate();
  if (renaming) {
    return (
      <li className="flex h-(--sidebar-row) items-center gap-2 pr-1 pl-5">
        <DocTypeIcon type={t.type} className="text-muted-foreground" />
        <InlineRename
          initial={t.name}
          label={`Rename template ${t.name}`}
          maxLength={200}
          errorText="Could not rename the template."
          onCommit={(name) => update.mutateAsync({ id: t.id, name })}
          onDone={() => setRenaming(false)}
          className="text-sm"
        />
      </li>
    );
  }
  return (
    <li className="group/doc relative">
      <Link
        to="/templates/$templateId"
        params={{ templateId: String(t.id) }}
        className="flex h-(--sidebar-row) items-center gap-2 rounded-md pr-8 pl-5 text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[status=active]:bg-sidebar-accent data-[status=active]:font-medium data-[status=active]:text-sidebar-accent-foreground"
      >
        <DocTypeIcon type={t.type} />
        <span className="truncate">{t.name}</span>
      </Link>
      <div className="absolute inset-y-0 right-0.5 flex items-center opacity-0 transition-opacity group-hover/doc:opacity-100 group-focus-within/doc:opacity-100 group-has-data-[state=open]/doc:opacity-100 pointer-coarse:opacity-100">
        <TemplateRowMenu
          template={t}
          onRename={() => setRenaming(true)}
          onDelete={() => setDeleting(true)}
        />
      </div>
      <DeleteTemplateDialog template={t} open={deleting} onOpenChange={setDeleting} />
    </li>
  );
}

/** "⋯" of a template row: New note from it; Edit, Rename, Delete if the user manages it. */
function TemplateRowMenu({
  template: t,
  onRename,
  onDelete,
}: {
  template: Template;
  onRename: () => void;
  onDelete: () => void;
}) {
  // Rename starts once the menu has let go of focus (see RowMenu in CollectionActionsMenu).
  const pending = useRef<(() => void) | null>(null);
  const newNote =
    t.project_id === null ? { template: t.id } : { template: t.id, project: t.project_id };
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-xs"
          className={menuButton}
          aria-label={`Actions for template ${t.name}`}
        >
          <MoreHorizontalIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        onCloseAutoFocus={(e) => {
          const run = pending.current;
          if (!run) return;
          pending.current = null;
          e.preventDefault();
          run();
        }}
      >
        <DropdownMenuItem asChild>
          <Link to="/new" search={newNote}>
            <FilePlusIcon /> New note from template
          </Link>
        </DropdownMenuItem>
        {t.can_manage && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Link to="/templates/$templateId" params={{ templateId: String(t.id) }}>
                <PencilIcon /> Edit
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem
              onSelect={() => {
                pending.current = onRename;
              }}
            >
              <TextCursorInputIcon /> Rename
            </DropdownMenuItem>
            <DropdownMenuItem variant="destructive" onSelect={onDelete}>
              <Trash2Icon /> Delete
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function DeleteTemplateDialog({
  template: t,
  open,
  onOpenChange,
}: {
  template: Template;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const del = useDeleteTemplate();
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete template “{t.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            Notes created from it stay as they are. This cannot be undone.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={del.isPending}
            onClick={(e) => {
              e.preventDefault();
              del.mutate(t.id, {
                onSuccess: () => {
                  onOpenChange(false);
                  toast.success(`Deleted template “${t.name}”`);
                },
                onError: (err) => {
                  onOpenChange(false);
                  toast.error(apiErrorMessage(err, "Could not delete the template."));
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
