// Admin → Projects (v6.0.0): every project with its owner, size, counts and
// who it is shared with; search and filters on the client (the list is
// loaded whole); row menu with access check, side panel, rename, transfer
// and delete.

import { useQueryClient } from "@tanstack/react-query";
import ArrowRightLeftIcon from "lucide-react/icons/arrow-right-left";
import KeyRoundIcon from "lucide-react/icons/key-round";
import PencilIcon from "lucide-react/icons/pencil";
import SearchIcon from "lucide-react/icons/search";
import SettingsIcon from "lucide-react/icons/settings";
import Trash2Icon from "lucide-react/icons/trash-2";
import { lazy, Suspense, useId, useState } from "react";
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
import { Badge } from "@/components/ui/badge";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { formatBytes } from "@/features/settings/log-labels";
import { NameDialog, RowMenuTrigger } from "@/features/settings/manager-ui";
import { useAdminProjects, useAdminUsers, useTransferProject } from "@/lib/api/admin";
import { isApiError } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";
import { queryKeys } from "@/lib/api/keys";
import { usePreferences } from "@/lib/api/preferences";
import { useDeleteProject, useRenameProject } from "@/lib/api/projects";
import type { AdminProject, ProjectShareEntry } from "@/lib/api/types";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { EffectiveAccessDialog } from "./EffectiveAccessDialog";
import {
  deleteBlockers,
  type EmptyFilter,
  filterAdminProjects,
  isEmptyProject,
  NO_PROJECT_FILTER,
  type ProjectFilter,
  projectOwners,
  type SharedFilter,
} from "./projects-admin";

const LocationSettingsSheet = lazy(() =>
  import("@/features/sidebar/LocationSettingsSheet").then((m) => ({
    default: m.LocationSettingsSheet,
  })),
);

type DialogState = {
  kind: "rename" | "settings" | "delete" | "transfer" | "access";
  project: AdminProject;
};

/** Every project with its owner, size and sharing; admins manage any of them. */
export function ProjectsPanel() {
  const qc = useQueryClient();
  const projects = useAdminProjects();
  const rename = useRenameProject();
  const prefs = usePreferences().data;
  const [filter, setFilter] = useState<ProjectFilter>(NO_PROJECT_FILTER);
  const [dialog, setDialog] = useState<DialogState | null>(null);
  const all = projects.data ?? [];
  const rows = filterAdminProjects(all, filter);
  const owners = projectOwners(all);
  const target = dialog?.project ?? null;
  const close = (o: boolean) => {
    if (!o) setDialog(null);
  };
  const refresh = () => qc.invalidateQueries({ queryKey: queryKeys.adminAll });
  const set = (patch: Partial<ProjectFilter>) => setFilter((f) => ({ ...f, ...patch }));
  const filtered =
    filter.q !== "" || filter.owner !== 0 || filter.shared !== "all" || filter.empty !== "all";

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div>
          <h2 className="font-semibold">Projects</h2>
          <p className="text-muted-foreground text-sm">
            Every project, its owner and who it is shared with. Share one from its settings (roles,
            users, groups) or by binding a role to it (Roles tab).
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-48 flex-1">
            <SearchIcon
              className="-translate-y-1/2 pointer-events-none absolute top-1/2 left-2.5 size-4 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              type="search"
              value={filter.q}
              onChange={(e) => set({ q: e.target.value })}
              placeholder="Search name, folder or owner"
              aria-label="Search projects"
              className="pl-8"
            />
          </div>
          <Select value={String(filter.owner)} onValueChange={(v) => set({ owner: Number(v) })}>
            <SelectTrigger size="sm" aria-label="Filter by owner" className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="0">Any owner</SelectItem>
              {owners.map((o) => (
                <SelectItem key={o.id} value={String(o.id)}>
                  {o.username || "—"}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={filter.shared} onValueChange={(v) => set({ shared: v as SharedFilter })}>
            <SelectTrigger size="sm" aria-label="Filter by sharing" className="w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">Shared or not</SelectItem>
              <SelectItem value="shared">Shared</SelectItem>
              <SelectItem value="private">Not shared</SelectItem>
            </SelectContent>
          </Select>
          <Select value={filter.empty} onValueChange={(v) => set({ empty: v as EmptyFilter })}>
            <SelectTrigger size="sm" aria-label="Filter by content" className="w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">Any content</SelectItem>
              <SelectItem value="empty">Empty</SelectItem>
              <SelectItem value="content">With content</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {projects.isPending ? (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-10" />
            <Skeleton className="h-10" />
          </div>
        ) : projects.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(projects.error, "Could not load projects.")}
          </p>
        ) : rows.length === 0 ? (
          <p className="py-6 text-center text-muted-foreground text-sm">
            {filtered ? "No project matches the filters." : "No projects yet."}
          </p>
        ) : (
          <div className="rounded-lg border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Project</TableHead>
                  <TableHead>Owner</TableHead>
                  <TableHead className="hidden lg:table-cell">Shared with</TableHead>
                  <TableHead className="hidden text-right sm:table-cell">Notes</TableHead>
                  <TableHead className="hidden text-right md:table-cell">Size</TableHead>
                  <TableHead className="hidden md:table-cell">Last change</TableHead>
                  <TableHead className="w-10">
                    <span className="sr-only">Actions</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((p) => (
                  <TableRow key={p.id}>
                    <TableCell className="whitespace-normal">
                      <div className="flex flex-col">
                        <span className="break-words font-medium">{p.name}</span>
                        <span className="break-all text-muted-foreground text-xs">
                          notes/{p.slug} · {p.collections_count}{" "}
                          {p.collections_count === 1 ? "collection" : "collections"}
                        </span>
                      </div>
                    </TableCell>
                    <TableCell>{p.owner_username || "—"}</TableCell>
                    <TableCell className="hidden whitespace-normal lg:table-cell">
                      <SharedWith entries={p.shared_with} />
                    </TableCell>
                    <TableCell className="hidden text-right tabular-nums sm:table-cell">
                      {p.document_count}
                      {p.archived_count > 0 && (
                        <span
                          className="block text-muted-foreground text-xs"
                          title="Archived notes still block deleting the project"
                        >
                          +{p.archived_count} archived
                        </span>
                      )}
                    </TableCell>
                    <TableCell
                      className="hidden text-right tabular-nums md:table-cell"
                      title={`${p.size_bytes} bytes: notes, attachments (${p.attachments_count}) and archive on disk`}
                    >
                      {formatBytes(p.size_bytes)}
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground md:table-cell">
                      {p.last_change_at > 0 ? (
                        <span title={formatDateTime(p.last_change_at, prefs)}>
                          {formatRelative(p.last_change_at)}
                        </span>
                      ) : (
                        "—"
                      )}
                    </TableCell>
                    <TableCell>
                      <DropdownMenu>
                        <RowMenuTrigger label={`Actions for ${p.name}`} />
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem
                            onSelect={() => setDialog({ kind: "access", project: p })}
                          >
                            <KeyRoundIcon /> Check access…
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            onSelect={() => setDialog({ kind: "settings", project: p })}
                          >
                            <SettingsIcon /> Settings…
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            onSelect={() => setDialog({ kind: "rename", project: p })}
                          >
                            <PencilIcon /> Rename
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            onSelect={() => setDialog({ kind: "transfer", project: p })}
                          >
                            <ArrowRightLeftIcon /> Transfer ownership…
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            variant="destructive"
                            onSelect={() => setDialog({ kind: "delete", project: p })}
                          >
                            <Trash2Icon /> Delete
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}

        <EffectiveAccessDialog
          open={dialog?.kind === "access"}
          onOpenChange={close}
          projectId={dialog?.kind === "access" ? dialog.project.id : null}
        />
        {target && (
          <NameDialog
            open={dialog?.kind === "rename"}
            onOpenChange={close}
            title={`Rename “${target.name}”`}
            description={`Names are unique per owner (${target.owner_username || "—"}). The folder notes/${target.slug} keeps its name.`}
            initial={target.name}
            submitText="Rename"
            pendingText="Renaming…"
            errorText="Could not rename the project."
            onSubmit={async (name) => {
              await rename.mutateAsync({ id: target.id, name });
              await refresh();
              setDialog(null);
              toast.success(`Renamed to “${name}”`);
            }}
          />
        )}
        {target && dialog?.kind === "settings" && (
          <Suspense fallback={null}>
            <LocationSettingsSheet
              projectId={target.id}
              open
              onOpenChange={(o) => {
                if (!o) {
                  setDialog(null);
                  refresh();
                }
              }}
            />
          </Suspense>
        )}
        <Dialog open={dialog?.kind === "transfer"} onOpenChange={close}>
          <DialogContent className="sm:max-w-sm">
            {target && dialog?.kind === "transfer" && (
              <TransferForm project={target} onDone={() => setDialog(null)} />
            )}
          </DialogContent>
        </Dialog>
        {target && (
          <DeleteDialog
            project={target}
            open={dialog?.kind === "delete"}
            onOpenChange={close}
            onDeleted={refresh}
          />
        )}
      </CardContent>
    </Card>
  );
}

const ACCESS_SHORT: Record<ProjectShareEntry["access"], string> = {
  view: "view",
  read: "read",
  write: "write",
  manage: "manage",
};

/** Compact badges: "Team · read", "@bob · write", "Ops · manage". */
function SharedWith({ entries }: { entries: ProjectShareEntry[] }) {
  if (entries.length === 0) return <span className="text-muted-foreground text-xs">Private</span>;
  const shown = entries.slice(0, 4);
  return (
    <div className="flex flex-wrap gap-1">
      {shown.map((e) => (
        <Badge
          key={`${e.kind}:${e.id}`}
          variant="secondary"
          className="font-normal"
          title={`${e.kind === "role" ? "Role" : e.kind === "user" ? "User" : "Group"} ${e.name}: ${e.access}`}
        >
          {e.kind === "user" ? `@${e.name}` : e.name} · {ACCESS_SHORT[e.access]}
        </Badge>
      ))}
      {entries.length > shown.length && (
        <Badge
          variant="outline"
          className="font-normal"
          title={entries
            .slice(shown.length)
            .map((e) => `${e.name} (${e.access})`)
            .join(", ")}
        >
          +{entries.length - shown.length}
        </Badge>
      )}
    </div>
  );
}

function DeleteDialog({
  project,
  open,
  onOpenChange,
  onDeleted,
}: {
  project: AdminProject;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onDeleted: () => void;
}) {
  const del = useDeleteProject();
  const [error, setError] = useState<string | null>(null);
  const blockers = deleteBlockers(project);
  const empty = isEmptyProject(project);

  return (
    <AlertDialog
      open={open}
      onOpenChange={(o) => {
        if (!o) setError(null);
        onOpenChange(o);
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{project.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            {empty
              ? `The project of ${project.owner_username || "a deleted user"} and its permissions are removed. This cannot be undone.`
              : `Only empty projects can be deleted. This one still has ${blockers}: move them out, or delete them for good from the archive, first.`}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {error && (
          <p className="text-destructive text-sm" role="alert">
            {error}
          </p>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel>{empty ? "Cancel" : "Close"}</AlertDialogCancel>
          {empty && (
            <AlertDialogAction
              variant="destructive"
              disabled={del.isPending}
              onClick={(e) => {
                e.preventDefault(); // keep the dialog open until the request finishes
                setError(null);
                del.mutate(project.id, {
                  onSuccess: () => {
                    onOpenChange(false);
                    onDeleted();
                    toast.success(`Deleted “${project.name}”`);
                  },
                  onError: (err) => {
                    // The row may be stale (someone added a note meanwhile).
                    setError(
                      isApiError(err) && err.code === "project_not_empty"
                        ? "The project is no longer empty: someone added notes or attachments meanwhile. Reload the list to see them."
                        : apiErrorMessage(err, "Could not delete the project."),
                    );
                    onDeleted();
                  },
                });
              }}
            >
              {del.isPending ? "Deleting…" : "Delete"}
            </AlertDialogAction>
          )}
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function TransferForm({ project, onDone }: { project: AdminProject; onDone: () => void }) {
  const id = useId();
  const users = useAdminUsers();
  const transfer = useTransferProject();
  const [ownerId, setOwnerId] = useState("");
  const candidates = (users.data ?? []).filter((u) => u.id !== project.owner_id);

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        const owner = Number(ownerId);
        if (!owner) return;
        transfer.mutate(
          { id: project.id, ownerId: owner },
          {
            onSuccess: (c) => {
              toast.success(`${c.name} now belongs to ${c.owner_username}`);
              onDone();
            },
          },
        );
      }}
    >
      <DialogHeader>
        <DialogTitle>Transfer “{project.name}”</DialogTitle>
        <DialogDescription>
          The new owner gets full access; {project.owner_username || "the current owner"} keeps
          access only through roles and entries.
        </DialogDescription>
      </DialogHeader>
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>New owner</Label>
        <Select value={ownerId} onValueChange={setOwnerId}>
          <SelectTrigger id={id} className="w-full">
            <SelectValue placeholder={users.isPending ? "Loading…" : "Choose a user"} />
          </SelectTrigger>
          <SelectContent>
            {candidates.map((u) => (
              <SelectItem key={u.id} value={String(u.id)}>
                {u.username}
                {u.disabled && <span className="text-muted-foreground text-xs">(disabled)</span>}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {transfer.isError && (
        <p className="text-destructive text-sm" role="alert">
          {/* The generic project_name_taken text speaks to the owner; here the server's is clearer. */}
          {isApiError(transfer.error) && transfer.error.code === "project_name_taken"
            ? transfer.error.message
            : apiErrorMessage(transfer.error, "Could not transfer the project.")}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" disabled={!ownerId || transfer.isPending}>
          {transfer.isPending ? "Transferring…" : "Transfer"}
        </Button>
      </DialogFooter>
    </form>
  );
}
