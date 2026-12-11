import { useId, useMemo } from "react";
import { Input } from "@/components/ui/input";
import { useProjectDocuments } from "@/lib/api/projects";
import { cn } from "@/lib/utils";
import { folderSuggestions } from "./location";

/**
 * Folder input with the collection's existing folders as suggestions.
 * Disabled at the project root (collectionId null): a folder needs a
 * collection. Callers render the label.
 */
export function FolderInput({
  id,
  projectId,
  collectionId,
  value,
  onChange,
  readOnly,
  className,
}: {
  id: string;
  projectId: number | null;
  collectionId: number | null;
  value: string;
  onChange: (v: string) => void;
  readOnly?: boolean;
  className?: string;
}) {
  const listId = useId();
  const noCollection = collectionId === null;
  const docs = useProjectDocuments(projectId ?? 0, {
    enabled: projectId !== null && !noCollection,
  });
  const suggestions = useMemo(
    () => folderSuggestions(docs.data, collectionId),
    [docs.data, collectionId],
  );
  return (
    <>
      <Input
        id={id}
        list={listId}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={noCollection ? "Needs a collection" : "Folder (optional)"}
        title={
          noCollection
            ? "Choose a collection to put the note in a folder."
            : "Folder inside the collection, e.g. api/v2. Leave empty for the collection root."
        }
        maxLength={1024}
        readOnly={readOnly}
        disabled={noCollection}
        autoComplete="off"
        spellCheck={false}
        className={cn("h-9 w-40", className)}
      />
      <datalist id={listId}>
        {suggestions.map((f) => (
          <option key={f} value={f} />
        ))}
      </datalist>
    </>
  );
}
