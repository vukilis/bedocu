// Side panel of a project or a collection (v2.4.0), opened from the row
// menu's Settings…: General (name, icon, color) and, for its managers
// (owner, admins, manage entries; v5.1.0), Permissions (PermissionsTab).
// Lazy-loaded: only the row menus import it, through React.lazy.

import type { LucideIcon } from "lucide-react";
import BriefcaseIcon from "lucide-react/icons/briefcase";
import LayersIcon from "lucide-react/icons/layers";
import { type FormEvent, useId, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  useCollections,
  useRenameCollection,
  useUpdateCollectionAppearance,
} from "@/lib/api/collections";
import { apiErrorMessage } from "@/lib/api/errors";
import {
  type Appearance,
  useProjects,
  useRenameProject,
  useUpdateProjectAppearance,
} from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import {
  LOCATION_COLORS,
  LOCATION_ICONS,
  locationColorClass,
  locationIcon,
  locationSwatchClass,
} from "./location-icons";
import { CollectionPermissionsTab, ProjectPermissionsTab } from "./PermissionsTab";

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
  // Projects: manage at the root; collections: manage at the collection.
  const canPermissions = (isCollection ? collection?.can_manage : project?.can_manage) ?? false;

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
              {canPermissions && <TabsTrigger value="permissions">Permissions</TabsTrigger>}
            </TabsList>
            <TabsContent value="general" className="pt-2">
              {collection ? (
                <CollectionGeneral
                  id={collection.id}
                  name={collection.name}
                  icon={collection.icon}
                  color={collection.color}
                  // Collections are renamed by whoever writes the project root;
                  // their appearance also by the collection's managers.
                  canRename={project.can_write}
                  canEdit={project.can_write || collection.can_manage}
                />
              ) : (
                <ProjectGeneral project={project} />
              )}
            </TabsContent>
            {canPermissions && (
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
      canRename={project.can_rename}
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
  canRename,
  canEdit,
}: {
  id: number;
  name: string;
  icon: string;
  color: string;
  canRename: boolean;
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
      canRename={canRename}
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
  canRename,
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
  /** May rename it. */
  canRename: boolean;
  /** May change its icon and color. */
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
            ? "Only the project's owner, admins and its managers can change these."
            : "You need write access to the project, or manage access here, to change these."}
        </p>
      )}
      {canEdit && !canRename && (
        <p className="text-muted-foreground text-sm">
          {kind === "project"
            ? "Only the project's owner and admins can rename it."
            : "Renaming needs write access to the project."}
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
            disabled={!canRename}
            onChange={(e) => setDraft(e.target.value)}
          />
          <Button
            type="submit"
            variant="outline"
            disabled={!canRename || !trimmed || trimmed === name || renaming}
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
