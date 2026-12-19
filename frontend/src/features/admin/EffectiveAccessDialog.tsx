// Effective access (v6.0.0): what one user may do in one project, at the
// root and in each collection, and which admin rule, ownership, role, user
// entry or group entry gives it. Opened from Admin → Projects ("Check
// access…") and reusable from the user detail sheet: preset either side
// with the props.

import LayersIcon from "lucide-react/icons/layers";
import { useId, useState } from "react";
import { Badge } from "@/components/ui/badge";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { type DirectoryPick, DirectoryPicker } from "@/features/directory/DirectoryPicker";
import { useAdminProjects, useEffectiveAccess } from "@/lib/api/admin";
import { apiErrorMessage } from "@/lib/api/errors";
import type { EffectiveLevel, LocationAccess } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { LEVEL_HINTS, LEVEL_LABELS, sourceLabel } from "./projects-admin";

const LEVEL_TONES: Record<EffectiveLevel, string> = {
  none: "bg-muted text-muted-foreground",
  view: "bg-slate-500/15 text-slate-700 dark:text-slate-300",
  read: "bg-sky-500/15 text-sky-700 dark:text-sky-300",
  write: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300",
  manage: "bg-violet-500/15 text-violet-700 dark:text-violet-300",
  full: "bg-amber-500/15 text-amber-700 dark:text-amber-300",
};

export interface EffectiveAccessDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Preset user (the picker can still change it). */
  user?: { id: number; name: string } | null;
  /** Preset project id (the picker can still change it). */
  projectId?: number | null;
}

/** Admin dialog: pick a user and a project, see the resolved access. */
export function EffectiveAccessDialog({
  open,
  onOpenChange,
  user,
  projectId,
}: EffectiveAccessDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Check access</DialogTitle>
          <DialogDescription>
            What a user may do in a project and why: the admin role, ownership, roles, their own
            entries and their groups. A collection entry counts only while the same role, user or
            group also has an entry on the project.
          </DialogDescription>
        </DialogHeader>
        {/* Mounted per opening, so the presets apply each time. */}
        {open && <AccessForm user={user ?? null} projectId={projectId ?? null} />}
      </DialogContent>
    </Dialog>
  );
}

function AccessForm({
  user: presetUser,
  projectId: presetProject,
}: {
  user: { id: number; name: string } | null;
  projectId: number | null;
}) {
  const projectSelectId = useId();
  const [user, setUser] = useState<Pick<DirectoryPick, "id" | "name"> | null>(presetUser);
  const [projectId, setProjectId] = useState<number | null>(presetProject);
  const projects = useAdminProjects();
  const access = useEffectiveAccess(user?.id ?? null, projectId);
  const sorted = [...(projects.data ?? [])].sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: "base" }),
  );

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-2">
          <span className="font-medium text-sm">User</span>
          <DirectoryPicker
            kind="user"
            value={user}
            exclude={[]}
            onChange={(p) => setUser({ id: p.id, name: p.name })}
            className="w-full flex-none"
          />
        </div>
        <div className="flex min-w-0 flex-col gap-2">
          <Label htmlFor={projectSelectId}>Project</Label>
          <Select
            value={projectId ? String(projectId) : ""}
            onValueChange={(v) => setProjectId(Number(v))}
          >
            <SelectTrigger id={projectSelectId} size="sm" className="w-full">
              <SelectValue placeholder={projects.isPending ? "Loading…" : "Choose a project"} />
            </SelectTrigger>
            <SelectContent>
              {sorted.map((p) => (
                <SelectItem key={p.id} value={String(p.id)}>
                  {p.name}
                  <span className="text-muted-foreground text-xs">{p.owner_username}</span>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      {!user || !projectId ? (
        <p className="text-muted-foreground text-sm">Pick a user and a project.</p>
      ) : access.isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-14" />
          <Skeleton className="h-14" />
        </div>
      ) : access.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(access.error, "Could not check the access.")}
        </p>
      ) : (
        <div className="flex flex-col gap-3">
          <p className="flex flex-wrap items-center gap-1.5 text-sm">
            <span className="font-medium">
              {access.data.user.display_name || access.data.user.username}
            </span>
            <span className="text-muted-foreground">@{access.data.user.username}</span>
            {access.data.user.is_admin && <Badge variant="secondary">admin</Badge>}
            {access.data.user.disabled && <Badge variant="destructive">disabled</Badge>}
            <span className="text-muted-foreground">
              in {access.data.project.name} (owner {access.data.project.owner_username || "—"})
            </span>
          </p>
          <ul className="divide-y rounded-md border">
            <AccessRow label="Project root" access={access.data.root} />
            {access.data.collections.map((c) => (
              <AccessRow key={c.id} label={c.name} access={c} collection />
            ))}
          </ul>
          {access.data.root.level === "none" && (
            <p className="text-muted-foreground text-xs">
              The project is hidden from this user: it does not appear in their sidebar, search or
              backups.
            </p>
          )}
        </div>
      )}
    </div>
  );
}

function AccessRow({
  label,
  access,
  collection,
}: {
  label: string;
  access: LocationAccess;
  collection?: boolean;
}) {
  return (
    <li className="flex flex-col gap-1.5 px-3 py-2">
      <div className="flex items-center gap-2">
        {collection && (
          <LayersIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        )}
        <span className="min-w-0 flex-1 truncate font-medium text-sm">{label}</span>
        <span
          className={cn("rounded-md px-2 py-0.5 font-medium text-xs", LEVEL_TONES[access.level])}
          title={LEVEL_HINTS[access.level]}
        >
          {LEVEL_LABELS[access.level]}
        </span>
      </div>
      {access.sources.length === 0 ? (
        <p className="text-muted-foreground text-xs">No role, entry or group grants access here.</p>
      ) : (
        <div className="flex flex-wrap gap-1">
          {access.sources.map((s) => (
            <Badge
              key={`${s.kind}:${s.id ?? 0}`}
              variant={s.override ? "default" : "outline"}
              className="font-normal"
            >
              {sourceLabel(s)}
            </Badge>
          ))}
        </div>
      )}
    </li>
  );
}
