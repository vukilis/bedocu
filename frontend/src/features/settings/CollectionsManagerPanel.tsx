import {
  FolderInputIcon,
  LayersIcon,
  PencilIcon,
  SettingsIcon,
  Trash2Icon,
  UsersIcon,
} from "lucide-react";
import { lazy, Suspense, useEffect, useId, useState } from "react";
import { toast } from "sonner";
import { Card, CardContent } from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu";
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
import {
  DeleteCollectionDialog,
  MoveCollectionDialog,
} from "@/features/sidebar/CollectionActionsMenu";
import { locationColorClass, locationIcon } from "@/features/sidebar/location-icons";
import { useCollections, useCreateCollection, useRenameCollection } from "@/lib/api/collections";
import { useProjects } from "@/lib/api/projects";
import type { Collection } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { AccessBadge, ManagerHeader, ManagerState, NameDialog, RowMenuTrigger } from "./manager-ui";
import { collectionAccess, collectionsProject, filterByName, isStaleProject } from "./managers";

const LocationSettingsSheet = lazy(() =>
  import("@/features/sidebar/LocationSettingsSheet").then((m) => ({
    default: m.LocationSettingsSheet,
  })),
);

type Dialog =
  | { kind: "rename" | "settings" | "move" | "delete"; collection: Collection }
  | { kind: "create" };

/**
 * The collections of one project (picked in a select, kept in the URL):
 * create, rename, settings (side panel), move to another project, delete.
 * Managing them needs write access at the project root.
 */
export function CollectionsManagerPanel({
  projectId: requested,
  onProjectChange,
  onProjectReset,
}: {
  projectId: number | undefined;
  onProjectChange: (projectId: number) => void;
  /** Drops a stale project from the URL (deleted, hidden or unknown). */
  onProjectReset: () => void;
}) {
  const selectId = useId();
  const projects = useProjects();
  const projectId = collectionsProject(projects.data ?? [], requested);
  const stale = isStaleProject(projects.data, requested);
  useEffect(() => {
    if (stale) onProjectReset();
  }, [stale, onProjectReset]);
  const project = projects.data?.find((p) => p.id === projectId);
  const collections = useCollections(projectId);
  const create = useCreateCollection();
  const rename = useRenameCollection();
  const [filter, setFilter] = useState("");
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = (o: boolean) => {
    if (!o) setDialog(null);
  };
  const rows = filterByName(collections.data ?? [], filter);
  const target = dialog && dialog.kind !== "create" ? dialog.collection : null;
  const canManage = project?.can_write ?? false;
  const canSettings = canManage || (project?.can_manage ?? false);

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <ManagerHeader
          title="Collections"
          description="Collections group a project's notes into sections. Anyone who can write the project manages them."
          filter={filter}
          onFilterChange={setFilter}
          filterLabel="Filter collections by name"
          newLabel={canManage ? "New collection" : undefined}
          onNew={() => setDialog({ kind: "create" })}
        >
          <label htmlFor={selectId} className="sr-only">
            Project
          </label>
          <Select
            value={projectId === null ? "" : String(projectId)}
            onValueChange={(v) => {
              setFilter("");
              onProjectChange(Number(v));
            }}
            disabled={projects.isPending || !projects.data?.length}
          >
            <SelectTrigger id={selectId} className="w-full sm:w-56">
              <SelectValue placeholder={projects.isPending ? "Loading…" : "No projects"} />
            </SelectTrigger>
            <SelectContent>
              {(projects.data ?? []).map((p) => (
                <SelectItem key={p.id} value={String(p.id)}>
                  {p.name}
                  {p.shared && <UsersIcon aria-label="shared" className="text-muted-foreground" />}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </ManagerHeader>
        {project && !canManage && (
          <p className="text-muted-foreground text-sm">
            You can't manage collections in “{project.name}”: that needs write access to the
            project.
          </p>
        )}
        <ManagerState
          pending={projects.isPending || (projectId !== null && collections.isPending)}
          error={projects.error ?? collections.error}
          errorText="Could not load collections."
          empty={rows.length === 0}
          emptyText={
            projectId === null
              ? "No projects yet. Create one in the Projects tab."
              : filter
                ? "No collection matches the filter."
                : "This project has no collections yet."
          }
        >
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Collection</TableHead>
                <TableHead className="hidden sm:table-cell">Folder</TableHead>
                <TableHead>Access</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((c) => {
                const Icon = locationIcon(c.icon, LayersIcon);
                return (
                  <TableRow key={c.id}>
                    <TableCell className="whitespace-normal">
                      <div className="flex items-center gap-2">
                        <Icon
                          className={cn(
                            "size-4 shrink-0",
                            locationColorClass(c.color) || "text-muted-foreground",
                          )}
                          aria-hidden="true"
                        />
                        <span className="break-words font-medium">{c.name}</span>
                      </div>
                    </TableCell>
                    <TableCell className="hidden break-all text-muted-foreground text-xs sm:table-cell">
                      {project ? `notes/${project.slug}/${c.slug}` : c.slug}
                    </TableCell>
                    <TableCell>
                      <AccessBadge access={collectionAccess(c)} />
                    </TableCell>
                    <TableCell>
                      {(canSettings || c.can_manage) && (
                        <DropdownMenu>
                          <RowMenuTrigger label={`Actions for collection ${c.name}`} />
                          <DropdownMenuContent align="end">
                            {canManage && (
                              <>
                                <DropdownMenuItem
                                  onSelect={() => setDialog({ kind: "rename", collection: c })}
                                >
                                  <PencilIcon /> Rename
                                </DropdownMenuItem>
                                <DropdownMenuItem
                                  onSelect={() => setDialog({ kind: "move", collection: c })}
                                >
                                  <FolderInputIcon /> Move to project…
                                </DropdownMenuItem>
                              </>
                            )}
                            <DropdownMenuItem
                              onSelect={() => setDialog({ kind: "settings", collection: c })}
                            >
                              <SettingsIcon /> Settings…
                            </DropdownMenuItem>
                            {canManage && (
                              <>
                                <DropdownMenuSeparator />
                                <DropdownMenuItem
                                  variant="destructive"
                                  onSelect={() => setDialog({ kind: "delete", collection: c })}
                                >
                                  <Trash2Icon /> Delete
                                </DropdownMenuItem>
                              </>
                            )}
                          </DropdownMenuContent>
                        </DropdownMenu>
                      )}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </ManagerState>

        {project && (
          <NameDialog
            open={dialog?.kind === "create"}
            onOpenChange={close}
            title="New collection"
            description={`A new section of “${project.name}”.`}
            submitText="Create"
            pendingText="Creating…"
            errorText="Could not create the collection."
            onSubmit={async (name) => {
              await create.mutateAsync({ projectId: project.id, name });
              setDialog(null);
              toast.success(`Created collection “${name}”`);
            }}
          />
        )}
        {target && (
          <NameDialog
            open={dialog?.kind === "rename"}
            onOpenChange={close}
            title={`Rename “${target.name}”`}
            description="Its folder on disk follows the new name; old links keep working."
            initial={target.name}
            submitText="Rename"
            pendingText="Renaming…"
            errorText="Could not rename the collection."
            onSubmit={async (name) => {
              await rename.mutateAsync({ id: target.id, name });
              setDialog(null);
              toast.success(`Renamed to “${name}”`);
            }}
          />
        )}
        {target && dialog?.kind === "settings" && (
          <Suspense fallback={null}>
            <LocationSettingsSheet
              projectId={target.project_id}
              collectionId={target.id}
              open
              onOpenChange={close}
            />
          </Suspense>
        )}
        {target && dialog?.kind === "move" && (
          <MoveCollectionDialog collection={target} open onOpenChange={close} />
        )}
        {target && (
          <DeleteCollectionDialog
            collection={target}
            open={dialog?.kind === "delete"}
            onOpenChange={close}
          />
        )}
      </CardContent>
    </Card>
  );
}
