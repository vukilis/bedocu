// Lazy entry points of the template dialogs, so menus that offer them
// (sidebar, note menu) don't carry the dialogs' code until one opens.
import { lazy, Suspense } from "react";
import type { Document } from "@/lib/api/types";
import type { NewNoteLocation } from "./TemplatePickerDialog";

export type { NewNoteLocation };

const Picker = lazy(() =>
  import("./TemplatePickerDialog").then((m) => ({ default: m.TemplatePickerDialog })),
);
const Templatize = lazy(() =>
  import("./TemplatizeDialog").then((m) => ({ default: m.TemplatizeDialog })),
);

/** "New from template…" dialog; renders nothing (and loads nothing) while closed. */
export function NewFromTemplateDialog({
  open,
  onOpenChange,
  location,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  location?: NewNoteLocation;
}) {
  if (!open) return null;
  return (
    <Suspense fallback={null}>
      <Picker open onOpenChange={onOpenChange} location={location} />
    </Suspense>
  );
}

/** "Templatize" dialog for doc (content and type as they are now). */
export function TemplatizeNoteDialog({
  open,
  onOpenChange,
  doc,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  doc: Pick<Document, "title" | "content" | "type" | "project_id" | "collection_id" | "dir">;
}) {
  if (!open) return null;
  return (
    <Suspense fallback={null}>
      <Templatize open onOpenChange={onOpenChange} doc={doc} />
    </Suspense>
  );
}
