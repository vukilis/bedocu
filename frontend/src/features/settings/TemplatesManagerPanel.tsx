import { useNavigate } from "@tanstack/react-router";
import { FolderInputIcon, PencilIcon, TextCursorInputIcon, Trash2Icon } from "lucide-react";
import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { docTypeInfo } from "@/features/documents/doc-types";
import { DeleteTemplateDialog } from "@/features/sidebar/TemplatesSection";
import { useMe } from "@/lib/api/auth";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects, writableProjects } from "@/lib/api/projects";
import { useTemplates, useUpdateTemplate } from "@/lib/api/templates";
import type { Template } from "@/lib/api/types";
import { formatDate, formatDateTime } from "@/lib/datetime";
import { ManagerHeader, ManagerState, NameDialog, RowMenuTrigger } from "./manager-ui";
import { filterTemplatesByScope, scopeProjectId, templateScopes } from "./managers";

type DialogState = { kind: "rename" | "scope" | "delete"; template: Template };

/**
 * Every template the user can use, filtered by scope and name. Rows the user
 * manages can be edited, renamed, moved to another scope and deleted.
 */
export function TemplatesManagerPanel() {
  const navigate = useNavigate();
  const scopeId = useId();
  const templates = useTemplates();
  const update = useUpdateTemplate();
  const prefs = usePreferences().data;
  const [scope, setScope] = useState("all");
  const [filter, setFilter] = useState("");
  const [dialog, setDialog] = useState<DialogState | null>(null);
  const close = (o: boolean) => {
    if (!o) setDialog(null);
  };
  const scopes = templateScopes(templates.data ?? []);
  // A scope whose last template went away falls back to All.
  const activeScope = scopes.some((s) => s.value === scope) ? scope : "all";
  const rows = filterTemplatesByScope(templates.data ?? [], activeScope, filter);
  const target = dialog?.template ?? null;
  const scopeProject = scopeProjectId(activeScope);

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <ManagerHeader
          title="Templates"
          description="Reusable note bodies. Workspace templates are for everyone and managed by admins; project templates by anyone who can write the project."
          filter={filter}
          onFilterChange={setFilter}
          filterLabel="Filter templates by name"
          newLabel="New template"
          onNew={() =>
            navigate({
              to: "/templates/new",
              search: scopeProject === null ? {} : { project: scopeProject },
            })
          }
        >
          <label htmlFor={scopeId} className="sr-only">
            Scope
          </label>
          <Select value={activeScope} onValueChange={setScope}>
            <SelectTrigger id={scopeId} className="w-full sm:w-48">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {scopes.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </ManagerHeader>
        <ManagerState
          pending={templates.isPending}
          error={templates.error}
          errorText="Could not load templates."
          empty={rows.length === 0}
          emptyText={
            filter || activeScope !== "all"
              ? "No template matches the filter."
              : "No templates yet."
          }
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Template</TableHead>
                <TableHead className="hidden md:table-cell">Type</TableHead>
                <TableHead>Scope</TableHead>
                <TableHead className="hidden sm:table-cell">Updated</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((t) => (
                <TableRow key={t.id}>
                  <TableCell className="whitespace-normal">
                    <div className="flex items-center gap-2">
                      <DocTypeIcon type={t.type} className="text-muted-foreground" />
                      <span className="break-words font-medium">{t.name}</span>
                    </div>
                  </TableCell>
                  <TableCell className="hidden text-muted-foreground md:table-cell">
                    {docTypeInfo(t.type).label}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {t.project_id === null ? "Workspace" : t.project_name}
                  </TableCell>
                  <TableCell
                    className="hidden text-muted-foreground tabular-nums sm:table-cell"
                    title={`${formatDateTime(t.updated_at, prefs)}${t.updated_by ? ` by ${t.updated_by.username}` : ""}`}
                  >
                    {formatDate(t.updated_at, prefs?.date_format ?? "DD.MM.YYYY")}
                  </TableCell>
                  <TableCell>
                    <DropdownMenu>
                      <RowMenuTrigger label={`Actions for template ${t.name}`} />
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem
                          onSelect={() =>
                            navigate({
                              to: "/templates/$templateId",
                              params: { templateId: String(t.id) },
                            })
                          }
                        >
                          <PencilIcon /> {t.can_manage ? "Edit" : "Open"}
                        </DropdownMenuItem>
                        {t.can_manage && (
                          <>
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "rename", template: t })}
                            >
                              <TextCursorInputIcon /> Rename
                            </DropdownMenuItem>
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "scope", template: t })}
                            >
                              <FolderInputIcon /> Change scope…
                            </DropdownMenuItem>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem
                              variant="destructive"
                              onSelect={() => setDialog({ kind: "delete", template: t })}
                            >
                              <Trash2Icon /> Delete
                            </DropdownMenuItem>
                          </>
                        )}
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </ManagerState>

        {target && (
          <NameDialog
            open={dialog?.kind === "rename"}
            onOpenChange={close}
            title={`Rename “${target.name}”`}
            initial={target.name}
            maxLength={200}
            submitText="Rename"
            pendingText="Renaming…"
            errorText="Could not rename the template."
            onSubmit={async (name) => {
              await update.mutateAsync({ id: target.id, name });
              setDialog(null);
              toast.success(`Renamed to “${name}”`);
            }}
          />
        )}
        {target && dialog?.kind === "scope" && (
          <ChangeScopeDialog template={target} open onOpenChange={close} />
        )}
        {target && (
          <DeleteTemplateDialog
            template={target}
            open={dialog?.kind === "delete"}
            onOpenChange={close}
          />
        )}
      </CardContent>
    </Card>
  );
}

const WORKSPACE = "workspace";

/**
 * Moves a template to the workspace (admins only) or another project the
 * user can write; the server moves the file and copies linked attachments.
 */
function ChangeScopeDialog({
  template,
  open,
  onOpenChange,
}: {
  template: Template;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const id = useId();
  const me = useMe().data;
  const projects = useProjects();
  const update = useUpdateTemplate();
  const current = template.project_id === null ? WORKSPACE : String(template.project_id);
  const [value, setValue] = useState(current);
  const options = writableProjects(projects.data).map((p) => ({ id: p.id, name: p.name }));
  if (template.project_id !== null && !options.some((p) => p.id === template.project_id)) {
    options.unshift({ id: template.project_id, name: template.project_name });
  }
  const showWorkspace = (me?.is_admin ?? false) || template.project_id === null;

  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (value === current) return;
    const projectId = value === WORKSPACE ? null : Number(value);
    update.mutate(
      { id: template.id, project_id: projectId },
      {
        onSuccess: (t) => {
          onOpenChange(false);
          toast.success(
            `Template moved to ${t.project_id === null ? "the workspace" : t.project_name}`,
          );
        },
      },
    );
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <form className="flex flex-col gap-4" onSubmit={submit}>
          <DialogHeader>
            <DialogTitle>Move “{template.name}”</DialogTitle>
            <DialogDescription>
              Workspace templates are usable by everyone; project templates by those who can read
              the project.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            <Label htmlFor={id}>Scope</Label>
            <Select
              value={value}
              onValueChange={(v) => {
                setValue(v);
                update.reset();
              }}
            >
              <SelectTrigger id={id} className="w-full">
                <SelectValue placeholder="Choose a project" />
              </SelectTrigger>
              <SelectContent>
                {showWorkspace && (
                  <SelectItem value={WORKSPACE} disabled={!me?.is_admin}>
                    Workspace (everyone)
                  </SelectItem>
                )}
                {options.map((p) => (
                  <SelectItem key={p.id} value={String(p.id)}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {update.isError && (
              <p className="text-destructive text-sm" role="alert">
                {apiErrorMessage(update.error, "Could not move the template.")}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={value === current || update.isPending}>
              {update.isPending ? "Moving…" : "Move"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
