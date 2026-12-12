// Side panel of a project or a collection (v2.4.0), opened from the row
// menu's Settings…: General (name, icon, color) and, for the project owner
// and admins, Permissions (project role bindings, collection overrides).
// Lazy-loaded: only the row menus import it, through React.lazy.

import type { LucideIcon } from "lucide-react";
import BriefcaseIcon from "lucide-react/icons/briefcase";
import LayersIcon from "lucide-react/icons/layers";
import PlusIcon from "lucide-react/icons/plus";
import Trash2Icon from "lucide-react/icons/trash-2";
import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { isApiError } from "@/lib/api/client";
import {
  useCollections,
  useRenameCollection,
  useUpdateCollectionAppearance,
} from "@/lib/api/collections";
import { apiErrorMessage } from "@/lib/api/errors";
import {
  useCollectionPermissions,
  useDeleteCollectionPermission,
  useDeleteProjectPermission,
  useProjectPermissions,
  useSetCollectionPermission,
  useSetProjectPermission,
} from "@/lib/api/permissions";
import {
  type Appearance,
  useProjects,
  useRenameProject,
  useUpdateProjectAppearance,
} from "@/lib/api/projects";
import type { AccessLevel, PermissionBinding, PermissionRole, Project } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import {
  ACCESS_LEVELS,
  accessLabel,
  collectionAccessRows,
  compareAccess,
  parseAccess,
  unboundRoles,
} from "./access";
import {
  LOCATION_COLORS,
  LOCATION_ICONS,
  locationColorClass,
  locationIcon,
  locationSwatchClass,
} from "./location-icons";

export function LocationSettingsSheet({
  projectId,
  collectionId,
  open,
  onOpenChange,
}: {
  projectId: number;
  /** Set for a collection's panel; absent for the project's. */
  collectionId?: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const projects = useProjects();
  const project = projects.data?.find((p) => p.id === projectId);
  const isCollection = collectionId !== undefined;
  const collections = useCollections(isCollection ? projectId : null);
  const collection = isCollection
    ? collections.data?.find((c) => c.id === collectionId)
    : undefined;
  const loading = projects.isPending || (isCollection && collections.isPending);
  const target = isCollection ? collection : project;

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full gap-0 overflow-y-auto sm:max-w-md">
        <SheetHeader className="pr-10">
          <SheetTitle className="truncate">
            {target?.name ?? (loading ? "Loading…" : "Not found")}
          </SheetTitle>
          <SheetDescription>
            {isCollection
              ? `Collection settings${project ? ` · ${project.name}` : ""}`
              : "Project settings"}
          </SheetDescription>
        </SheetHeader>
        {loading ? (
          <div className="flex flex-col gap-3 px-4" role="status" aria-label="Loading">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-32 w-full" />
          </div>
        ) : !project || !target ? (
          <p className="px-4 text-muted-foreground text-sm">
            This {isCollection ? "collection" : "project"} no longer exists.
          </p>
        ) : (
          <Tabs defaultValue="general" className="px-4 pb-6">
            <TabsList>
              <TabsTrigger value="general">General</TabsTrigger>
              {project.can_manage && <TabsTrigger value="permissions">Permissions</TabsTrigger>}
            </TabsList>
            <TabsContent value="general" className="pt-2">
              {collection ? (
                <CollectionGeneral
                  id={collection.id}
                  name={collection.name}
                  icon={collection.icon}
                  color={collection.color}
                  // Collections are managed by whoever writes the project root.
                  canEdit={project.can_write}
                />
              ) : (
                <ProjectGeneral project={project} />
              )}
            </TabsContent>
            {project.can_manage && (
              <TabsContent value="permissions" className="pt-2">
                {collection ? (
                  <CollectionPermissionsTab collectionId={collection.id} project={project} />
                ) : (
                  <ProjectPermissionsTab projectId={project.id} />
                )}
              </TabsContent>
            )}
          </Tabs>
        )}
      </SheetContent>
    </Sheet>
  );
}

// ---------------------------------------------------------------- general

function ProjectGeneral({ project }: { project: Project }) {
  const rename = useRenameProject();
  const appearance = useUpdateProjectAppearance();
  return (
    <GeneralForm
      kind="project"
      name={project.name}
      icon={project.icon}
      color={project.color}
      defaultIcon={BriefcaseIcon}
      canEdit={project.can_manage}
      renaming={rename.isPending}
      onRename={(name) => rename.mutateAsync({ id: project.id, name })}
      onAppearance={(a) => appearance.mutateAsync({ id: project.id, ...a })}
    />
  );
}

function CollectionGeneral({
  id,
  name,
  icon,
  color,
  canEdit,
}: {
  id: number;
  name: string;
  icon: string;
  color: string;
  canEdit: boolean;
}) {
  const rename = useRenameCollection();
  const appearance = useUpdateCollectionAppearance();
  return (
    <GeneralForm
      kind="collection"
      name={name}
      icon={icon}
      color={color}
      defaultIcon={LayersIcon}
      canEdit={canEdit}
      renaming={rename.isPending}
      onRename={(n) => rename.mutateAsync({ id, name: n })}
      onAppearance={(a) => appearance.mutateAsync({ id, ...a })}
    />
  );
}

function GeneralForm({
  kind,
  name,
  icon,
  color,
  defaultIcon,
  canEdit,
  renaming,
  onRename,
  onAppearance,
}: {
  kind: "project" | "collection";
  name: string;
  icon: string;
  color: string;
  defaultIcon: LucideIcon;
  canEdit: boolean;
  renaming: boolean;
  onRename: (name: string) => Promise<unknown>;
  onAppearance: (a: Appearance) => Promise<unknown>;
}) {
  const nameId = useId();
  const [draft, setDraft] = useState(name);
  const trimmed = draft.trim();
  const Preview = locationIcon(icon, defaultIcon);
  const colorClass = locationColorClass(color);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!trimmed || trimmed === name) return;
    onRename(trimmed).then(
      () => toast.success(`Renamed to “${trimmed}”`),
      (err: unknown) => toast.error(apiErrorMessage(err, `Could not rename the ${kind}.`)),
    );
  };
  const change = (a: Appearance) => {
    onAppearance(a).catch((err: unknown) =>
      toast.error(apiErrorMessage(err, `Could not change the ${kind}'s appearance.`)),
    );
  };

  return (
    <div className="flex flex-col gap-6">
      {!canEdit && (
        <p className="text-muted-foreground text-sm">
          {kind === "project"
            ? "Only the project's owner and admins can change these."
            : "You need write access to the project to change these."}
        </p>
      )}
      <form className="flex flex-col gap-2" onSubmit={submit}>
        <Label htmlFor={nameId}>Name</Label>
        <div className="flex gap-2">
          <div className="grid size-9 shrink-0 place-items-center rounded-md border">
            <Preview className={cn("size-4", colorClass || "text-muted-foreground")} />
          </div>
          <Input
            id={nameId}
            value={draft}
            maxLength={100}
            disabled={!canEdit}
            onChange={(e) => setDraft(e.target.value)}
          />
          <Button
            type="submit"
            variant="outline"
            disabled={!canEdit || !trimmed || trimmed === name || renaming}
          >
            Save
          </Button>
        </div>
      </form>

      <fieldset className="flex flex-col gap-2" disabled={!canEdit}>
        <legend className="mb-2 font-medium text-sm">Icon</legend>
        <div className="grid grid-cols-8 gap-1">
          <IconChoice
            label="Default"
            Icon={defaultIcon}
            selected={!LOCATION_ICONS.has(icon)}
            onSelect={() => change({ icon: "" })}
          />
          {[...LOCATION_ICONS].map(([n, Icon]) => (
            <IconChoice
              key={n}
              label={n}
              Icon={Icon}
              selected={icon === n}
              onSelect={() => change({ icon: n })}
            />
          ))}
        </div>
      </fieldset>

      <fieldset className="flex flex-col gap-2" disabled={!canEdit}>
        <legend className="mb-2 font-medium text-sm">Color</legend>
        <div className="flex flex-wrap gap-2">
          <ColorChoice
            label="Default"
            swatch="border border-muted-foreground/50 bg-transparent"
            selected={!colorClass}
            onSelect={() => change({ color: "" })}
          />
          {LOCATION_COLORS.map((c) => (
            <ColorChoice
              key={c}
              label={c}
              swatch={locationSwatchClass(c)}
              selected={color === c}
              onSelect={() => change({ color: c })}
            />
          ))}
        </div>
      </fieldset>
    </div>
  );
}

function IconChoice({
  label,
  Icon,
  selected,
  onSelect,
}: {
  label: string;
  Icon: LucideIcon;
  selected: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      aria-pressed={selected}
      title={label}
      onClick={onSelect}
      className={cn(
        "grid aspect-square place-items-center rounded-md text-muted-foreground outline-none hover:bg-accent hover:text-accent-foreground focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50",
        selected && "bg-accent text-accent-foreground ring-2 ring-ring",
      )}
    >
      <Icon className="size-4" aria-hidden="true" />
    </button>
  );
}

function ColorChoice({
  label,
  swatch,
  selected,
  onSelect,
}: {
  label: string;
  swatch: string;
  selected: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      aria-pressed={selected}
      title={label}
      onClick={onSelect}
      className={cn(
        "size-7 rounded-full outline-none ring-offset-2 ring-offset-background focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50",
        swatch,
        selected && "ring-2 ring-foreground",
      )}
    />
  );
}

// ---------------------------------------------------------------- permissions

/** View / Read / Write picker, each with what it allows. */
function AccessSelect({
  value,
  onChange,
  label,
  disabled,
}: {
  value: AccessLevel;
  onChange: (v: AccessLevel) => void;
  label: string;
  disabled?: boolean;
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(parseAccess(v))} disabled={disabled}>
      <SelectTrigger size="sm" className="w-28 shrink-0" aria-label={label}>
        {/* Only the label in the trigger; the items also carry a description. */}
        <SelectValue>{ACCESS_LEVELS.find((a) => a.level === value)?.label}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {ACCESS_LEVELS.map((a) => (
          <SelectItem key={a.level} value={a.level}>
            <span className="flex flex-col">
              <span>{a.label}</span>
              <span className="text-muted-foreground text-xs">{a.description}</span>
            </span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function AccessLegend() {
  return (
    <ul className="flex flex-col gap-0.5 text-muted-foreground text-xs">
      {ACCESS_LEVELS.map((a) => (
        <li key={a.level}>
          <span className="font-medium text-foreground">{a.label}</span>: {a.description}.
        </li>
      ))}
    </ul>
  );
}

/** Loading / error state of a permissions answer; null when the data is there. */
function PermissionsState({ query }: { query: { isPending: boolean; error: unknown } }) {
  if (query.isPending) {
    return (
      <div className="flex flex-col gap-2" role="status" aria-label="Loading permissions">
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-8 w-full" />
      </div>
    );
  }
  const err = query.error;
  return (
    <p className="text-muted-foreground text-sm" role="alert">
      {isApiError(err) && err.status === 403
        ? "Only the project's owner and admins can manage its permissions."
        : apiErrorMessage(err, "Could not load the permissions.")}
    </p>
  );
}

/** A role row: name, access select, remove. */
function BindingRow({
  binding,
  hint,
  busy,
  onAccess,
  onRemove,
}: {
  binding: PermissionBinding;
  hint?: string;
  busy: boolean;
  onAccess: (a: AccessLevel) => void;
  onRemove: () => void;
}) {
  return (
    <li className="flex items-center gap-2 py-1.5">
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-sm">{binding.role_name}</span>
        {hint && <span className="text-muted-foreground text-xs">{hint}</span>}
      </span>
      <AccessSelect
        value={binding.access}
        onChange={onAccess}
        label={`Access of ${binding.role_name}`}
        disabled={busy}
      />
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={`Remove ${binding.role_name}`}
        disabled={busy}
        onClick={onRemove}
      >
        <Trash2Icon />
      </Button>
    </li>
  );
}

/** "Add role" form: a role not bound yet and its access. */
function AddRoleForm({
  roles,
  label,
  emptyText,
  busy,
  onAdd,
}: {
  roles: readonly PermissionRole[];
  label: string;
  emptyText: string;
  busy: boolean;
  onAdd: (roleId: number, access: AccessLevel, done: () => void) => void;
}) {
  const [roleId, setRoleId] = useState("");
  const [access, setAccess] = useState<AccessLevel>("read");
  if (roles.length === 0) return <p className="text-muted-foreground text-xs">{emptyText}</p>;
  return (
    <form
      className="flex items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (roleId) onAdd(Number(roleId), access, () => setRoleId(""));
      }}
    >
      <Select value={roleId} onValueChange={setRoleId}>
        <SelectTrigger size="sm" className="min-w-0 flex-1" aria-label={label}>
          <SelectValue placeholder={`${label}…`} />
        </SelectTrigger>
        <SelectContent>
          {roles.map((r) => (
            <SelectItem key={r.id} value={String(r.id)}>
              {r.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <AccessSelect value={access} onChange={setAccess} label="Access" />
      <Button type="submit" size="sm" variant="outline" disabled={!roleId || busy}>
        <PlusIcon /> Add
      </Button>
    </form>
  );
}

function ProjectPermissionsTab({ projectId }: { projectId: number }) {
  const perms = useProjectPermissions(projectId);
  const set = useSetProjectPermission();
  const del = useDeleteProjectPermission();
  const busy = set.isPending || del.isPending;
  const onError = (fallback: string) => (err: unknown) =>
    toast.error(apiErrorMessage(err, fallback));

  if (!perms.data) return <PermissionsState query={perms} />;
  const { bindings, roles } = perms.data;
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <p className="text-muted-foreground text-sm">
          Users get access to this project through their roles. The owner and admins always have
          full access.
        </p>
        <AccessLegend />
      </div>
      {bindings.length === 0 ? (
        <p className="text-muted-foreground text-sm">No roles yet: only you and admins see it.</p>
      ) : (
        <ul className="divide-y">
          {bindings.map((b) => (
            <BindingRow
              key={b.role_id}
              binding={b}
              busy={busy}
              onAccess={(access) =>
                set.mutate(
                  { projectId, roleId: b.role_id, access },
                  { onError: onError(`Could not change ${b.role_name}.`) },
                )
              }
              onRemove={() =>
                del.mutate(
                  { projectId, roleId: b.role_id },
                  {
                    onSuccess: () => toast.success(`Removed ${b.role_name}`),
                    onError: onError(`Could not remove ${b.role_name}.`),
                  },
                )
              }
            />
          ))}
        </ul>
      )}
      <AddRoleForm
        roles={unboundRoles(roles, bindings)}
        label="Add role"
        emptyText="Every role is bound already."
        busy={busy}
        onAdd={(roleId, access, done) =>
          set.mutate(
            { projectId, roleId, access },
            { onSuccess: done, onError: onError("Could not add the role.") },
          )
        }
      />
      <p className="text-muted-foreground text-xs">
        Removing a role also removes its overrides on this project's collections.
      </p>
    </div>
  );
}

function CollectionPermissionsTab({
  collectionId,
  project,
}: {
  collectionId: number;
  project: Project;
}) {
  const perms = useCollectionPermissions(collectionId);
  const set = useSetCollectionPermission();
  const del = useDeleteCollectionPermission();
  const busy = set.isPending || del.isPending;
  const onError = (fallback: string) => (err: unknown) =>
    toast.error(apiErrorMessage(err, fallback));

  if (!perms.data) return <PermissionsState query={perms} />;
  const { inherited, overrides, roles } = perms.data;
  const rows = collectionAccessRows(inherited, overrides);
  const inheritedOf = new Map(rows.map((r) => [r.role_id, r.inherited]));
  const vars = (roleId: number) => ({ collectionId, projectId: project.id, roleId });

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-2">
        <h3 className="font-medium text-sm">Inherited from project</h3>
        {rows.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            No roles are bound to “{project.name}”: only its owner and admins have access.
          </p>
        ) : (
          <ul className="divide-y">
            {rows.map((r) => (
              <li key={r.role_id} className="flex items-center gap-2 py-1.5">
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate text-sm">{r.role_name}</span>
                  <span className="text-muted-foreground text-xs">
                    from project “{project.name}”
                    {r.override && ` · overridden here: ${accessLabel(r.override)}`}
                  </span>
                </span>
                <span className={cn("text-sm", r.override && "text-muted-foreground line-through")}>
                  {accessLabel(r.inherited)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="font-medium text-sm">Overrides on this collection</h3>
        <p className="text-muted-foreground text-xs">
          An override replaces a role's project access inside this collection and its folders. It
          can narrow it (e.g. Write → View) or widen it (e.g. Read → Write). Only roles bound to the
          project can have one.
        </p>
        <AccessLegend />
        {overrides.length > 0 && (
          <ul className="divide-y">
            {overrides.map((o) => {
              const from = inheritedOf.get(o.role_id);
              const cmp = from ? compareAccess(from, o.access) : 0;
              const hint = from
                ? `Project: ${accessLabel(from)}${cmp < 0 ? " · narrowed" : cmp > 0 ? " · widened" : ""}`
                : undefined;
              return (
                <BindingRow
                  key={o.role_id}
                  binding={o}
                  hint={hint}
                  busy={busy}
                  onAccess={(access) =>
                    set.mutate(
                      { ...vars(o.role_id), access },
                      { onError: onError(`Could not change ${o.role_name}.`) },
                    )
                  }
                  onRemove={() =>
                    del.mutate(vars(o.role_id), {
                      onSuccess: () => toast.success(`${o.role_name} inherits the project again`),
                      onError: onError(`Could not remove the override of ${o.role_name}.`),
                    })
                  }
                />
              );
            })}
          </ul>
        )}
        <AddRoleForm
          roles={unboundRoles(roles, overrides)}
          label="Add override"
          emptyText={
            roles.length === 0
              ? "Bind a role to the project first (project Settings → Permissions)."
              : "Every project role has an override already."
          }
          busy={busy}
          onAdd={(roleId, access, done) =>
            set.mutate(
              { ...vars(roleId), access },
              { onSuccess: done, onError: onError("Could not add the override.") },
            )
          }
        />
      </section>
    </div>
  );
}
