import { BriefcaseIcon, LayersIcon, PencilIcon, SettingsIcon, Trash2Icon } from "lucide-react";
import { lazy, Suspense, useState } from "react";
import { toast } from "sonner";
import { Card, CardContent } from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { DeleteProjectDialog } from "@/features/projects/ProjectActionsMenu";
import { locationColorClass, locationIcon } from "@/features/sidebar/location-icons";
import { useProjects, useRenameProject } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { AccessBadge, ManagerHeader, ManagerState, NameDialog, RowMenuTrigger } from "./manager-ui";
import { filterByName, projectAccess } from "./managers";

const LocationSettingsSheet = lazy(() =>
  import("@/features/sidebar/LocationSettingsSheet").then((m) => ({
    default: m.LocationSettingsSheet,
  })),
);

type Dialog = { kind: "rename" | "settings" | "delete"; project: Project } | { kind: "create" };

/** Every visible project: create, rename, settings (side panel), delete. */
export function ProjectsManagerPanel({
  onOpenCollections,
}: {
  onOpenCollections: (projectId: number) => void;
}) {
  const projects = useProjects();
  const rename = useRenameProject();
  const [filter, setFilter] = useState("");
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = (o: boolean) => {
    if (!o) setDialog(null);
  };
  const rows = filterByName(projects.data ?? [], filter);
  const target = dialog && dialog.kind !== "create" ? dialog.project : null;

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <ManagerHeader
          title="Projects"
          description="Projects you own or that are shared with you. A new project is private to you until it is shared."
          filter={filter}
          onFilterChange={setFilter}
          filterLabel="Filter projects by name"
          newLabel="New project"
          onNew={() => setDialog({ kind: "create" })}
        />
        <ManagerState
          pending={projects.isPending}
          error={projects.error}
          errorText="Could not load projects."
          empty={rows.length === 0}
          emptyText={filter ? "No project matches the filter." : "No projects yet."}
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Project</TableHead>
                <TableHead className="hidden sm:table-cell">Owner</TableHead>
                <TableHead>Access</TableHead>
                <TableHead className="hidden text-right sm:table-cell">Notes</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((p) => {
                const Icon = locationIcon(p.icon, BriefcaseIcon);
                return (
                  <TableRow key={p.id}>
                    <TableCell className="whitespace-normal">
                      <div className="flex items-center gap-2">
                        <Icon
                          className={cn(
                            "size-4 shrink-0",
                            locationColorClass(p.color) || "text-muted-foreground",
                          )}
                          aria-hidden="true"
                        />
                        <span className="break-words font-medium">{p.name}</span>
                      </div>
                    </TableCell>
                    <TableCell className="hidden sm:table-cell">
                      {p.owned ? "You" : p.owner_username || "—"}
                    </TableCell>
                    <TableCell>
                      <AccessBadge
                        access={projectAccess(p)}
                        title={
                          p.can_write_any !== p.can_write || p.can_read_any !== p.can_read
                            ? "Access at the project root; some collections grant more"
                            : undefined
                        }
                      />
                    </TableCell>
                    <TableCell className="hidden text-right tabular-nums sm:table-cell">
                      {p.document_count}
                    </TableCell>
                    <TableCell>
                      <DropdownMenu>
                        <RowMenuTrigger label={`Actions for ${p.name}`} />
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => onOpenCollections(p.id)}>
                            <LayersIcon /> Open collections
                          </DropdownMenuItem>
                          {(p.can_manage || p.can_rename) && <DropdownMenuSeparator />}
                          {p.can_rename && (
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "rename", project: p })}
                            >
                              <PencilIcon /> Rename
                            </DropdownMenuItem>
                          )}
                          {(p.can_manage || p.can_rename) && (
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "settings", project: p })}
                            >
                              <SettingsIcon /> Settings…
                            </DropdownMenuItem>
                          )}
                          {p.can_rename && (
                            <DropdownMenuItem
                              variant="destructive"
                              onSelect={() => setDialog({ kind: "delete", project: p })}
                            >
                              <Trash2Icon /> Delete
                            </DropdownMenuItem>
                          )}
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </ManagerState>

        <CreateProjectDialog
          open={dialog?.kind === "create"}
          onOpenChange={close}
          onCreated={(p) => toast.success(`Created project “${p.name}”`)}
        />
        {target && (
          <NameDialog
            open={dialog?.kind === "rename"}
            onOpenChange={close}
            title={`Rename “${target.name}”`}
            initial={target.name}
            submitText="Rename"
            pendingText="Renaming…"
            errorText="Could not rename the project."
            onSubmit={async (name) => {
              await rename.mutateAsync({ id: target.id, name });
              setDialog(null);
              toast.success(`Renamed to “${name}”`);
            }}
          />
        )}
        {target && dialog?.kind === "settings" && (
          <Suspense fallback={null}>
            <LocationSettingsSheet projectId={target.id} open onOpenChange={close} />
          </Suspense>
        )}
        {target && (
          <DeleteProjectDialog
            project={target}
            open={dialog?.kind === "delete"}
            onOpenChange={close}
          />
        )}
      </CardContent>
    </Card>
  );
}
