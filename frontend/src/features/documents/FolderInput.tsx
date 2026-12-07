import { useId, useMemo } from "react";
import { Input } from "@/components/ui/input";
import { useCategoryDocuments } from "@/lib/api/categories";
import { cn } from "@/lib/utils";

/** Folder input with the category's existing folders as suggestions. Callers render the label. */
export function FolderInput({
  id,
  categoryId,
  value,
  onChange,
  readOnly,
  className,
}: {
  id: string;
  categoryId: number | null;
  value: string;
  onChange: (v: string) => void;
  readOnly?: boolean;
  className?: string;
}) {
  const listId = useId();
  const docs = useCategoryDocuments(categoryId ?? 0, { enabled: categoryId !== null });
  const suggestions = useMemo(() => {
    const all = new Set<string>();
    for (const d of docs.data ?? []) {
      const parts = d.folder ? d.folder.split("/") : [];
      parts.forEach((_, i) => {
        all.add(parts.slice(0, i + 1).join("/"));
      });
    }
    return [...all].sort();
  }, [docs.data]);
  return (
    <>
      <Input
        id={id}
        list={listId}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="Folder (optional)"
        title="Folder inside the category, e.g. api/v2. Leave empty for the category root."
        maxLength={1024}
        readOnly={readOnly}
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
