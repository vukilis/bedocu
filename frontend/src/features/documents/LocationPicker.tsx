import CircleOffIcon from "lucide-react/icons/circle-off";
import PlusIcon from "lucide-react/icons/plus";
import { useId, useMemo, useState } from "react";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useCollections } from "@/lib/api/collections";
import { useProjects } from "@/lib/api/projects";
import { cn } from "@/lib/utils";
import { CreateCollectionDialog } from "./CreateCollectionDialog";
import { FolderInput } from "./FolderInput";
import { type PickedLocation, withCollection, withFolder, withProject } from "./location";
import { ProjectSelect } from "./ProjectSelect";

const ROOT = "__root__";
const NEW = "__new__";

/** Per-field classes, so the dialog can stack the fields and the editor header can lay them in a row. */
export interface LocationPickerClasses {
  /** Wraps one label + control. */
  field?: string;
  label?: string;
  project?: string;
  collection?: string;
  folder?: string;
}

/**
 * Where a note goes: project → collection ("No collection", i.e. the project root, or one of the
 * project's collections) → folder inside the collection. Changing the
 * project resets the collection and folder; changing the collection resets
 * the folder; the folder needs a collection (location.ts holds the rules).
 * "+ New collection…" (writable projects) creates one and selects it.
 * Renders three label + control fields as siblings. requireCollection
 * drops the "No collection" choice (e.g. moving a folder, which lives
 * only inside a collection); folderLabel renames the folder field.
 */
export function LocationPicker({
  value,
  onChange,
  readOnly,
  classes = {},
  requireCollection,
  folderLabel = "Folder",
}: {
  value: PickedLocation;
  onChange: (loc: PickedLocation) => void;
  readOnly?: boolean;
  classes?: LocationPickerClasses;
  requireCollection?: boolean;
  folderLabel?: string;
}) {
  const projectId = useId();
  const collectionId = useId();
  const folderId = useId();
  const collections = useCollections(value.project_id);
  const sorted = useMemo(
    () => [...(collections.data ?? [])].sort((a, b) => a.name.localeCompare(b.name)),
    [collections.data],
  );
  const loading = value.project_id !== null && collections.isPending;
  const writable = useProjects().data?.find((p) => p.id === value.project_id)?.can_write ?? false;
  const [creating, setCreating] = useState(false);
  const collectionValue =
    value.collection_id !== null ? String(value.collection_id) : requireCollection ? "" : ROOT;

  return (
    <>
      <div className={classes.field}>
        <Label htmlFor={projectId} className={classes.label}>
          Project
        </Label>
        <ProjectSelect
          id={projectId}
          value={value.project_id}
          onChange={(id) => onChange(withProject(value, id))}
          disabled={readOnly}
          className={classes.project}
        />
      </div>
      <div className={classes.field}>
        <Label htmlFor={collectionId} className={classes.label}>
          Collection
        </Label>
        <Select
          value={collectionValue}
          onValueChange={(v) => {
            if (v === NEW) setCreating(true);
            else onChange(withCollection(value, v === ROOT ? null : Number(v)));
          }}
          disabled={readOnly || value.project_id === null || loading}
        >
          <SelectTrigger
            id={collectionId}
            className={cn("w-44", classes.collection)}
            aria-label="Collection"
          >
            <SelectValue placeholder={loading ? "Loading…" : "Choose a collection"} />
          </SelectTrigger>
          <SelectContent position="popper" align="start">
            {!requireCollection && (
              <SelectItem value={ROOT} disabled={!writable && value.collection_id !== null}>
                <CircleOffIcon className="text-muted-foreground" /> No collection
              </SelectItem>
            )}
            {!requireCollection && sorted.length > 0 && <SelectSeparator />}
            {sorted.map((c) => (
              // Collections the user can't write (an override) can't be picked, unless current.
              <SelectItem
                key={c.id}
                value={String(c.id)}
                disabled={!c.can_write && c.id !== value.collection_id}
              >
                {c.name}
              </SelectItem>
            ))}
            {writable && (
              <>
                {(sorted.length > 0 || !requireCollection) && <SelectSeparator />}
                <SelectItem value={NEW}>
                  <PlusIcon /> New collection…
                </SelectItem>
              </>
            )}
          </SelectContent>
        </Select>
        {value.project_id !== null && (
          <CreateCollectionDialog
            projectId={value.project_id}
            open={creating}
            onOpenChange={setCreating}
            onCreated={(c) => onChange(withCollection(value, c.id))}
          />
        )}
      </div>
      <div className={classes.field}>
        <Label htmlFor={folderId} className={classes.label}>
          {folderLabel}
        </Label>
        <FolderInput
          id={folderId}
          projectId={value.project_id}
          collectionId={value.collection_id}
          value={value.folder}
          onChange={(folder) => onChange(withFolder(value, folder))}
          readOnly={readOnly}
          className={classes.folder}
        />
      </div>
    </>
  );
}
