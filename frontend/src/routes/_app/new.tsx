import { createFileRoute } from "@tanstack/react-router";
import { NewDocumentEditor } from "@/features/documents/DocumentEditor";
import { preloadEditor } from "@/features/editor/preload";

interface NewSearch {
  /** Preselected category id. */
  category?: number;
  /** Preselected folder inside the category, e.g. "api/v2". */
  folder?: string;
}

export const Route = createFileRoute("/_app/new")({
  validateSearch: (search: Record<string, unknown>): NewSearch => {
    const out: NewSearch = {};
    const n = Number(search.category);
    if (Number.isInteger(n) && n > 0) out.category = n;
    if (typeof search.folder === "string" && search.folder !== "") out.folder = search.folder;
    return out;
  },
  loader: () => preloadEditor(),
  component: NewPage,
});

function NewPage() {
  const { category, folder } = Route.useSearch();
  // Remount on ?category= / ?folder= change so the preselection applies.
  return (
    <NewDocumentEditor
      key={`${category ?? 0}:${folder ?? ""}`}
      defaultCategoryId={category}
      defaultFolder={folder}
    />
  );
}
