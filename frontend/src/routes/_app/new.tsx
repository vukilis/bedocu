import { createFileRoute } from "@tanstack/react-router";
import { NewDocumentEditor } from "@/features/documents/DocumentEditor";
import { preloadEditor } from "@/features/editor/preload";

interface NewSearch {
  /** Preselected project id. */
  project?: number;
  /** Preselected folder inside the project, e.g. "api/v2". */
  folder?: string;
}

export const Route = createFileRoute("/_app/new")({
  validateSearch: (search: Record<string, unknown>): NewSearch => {
    const out: NewSearch = {};
    const n = Number(search.project);
    if (Number.isInteger(n) && n > 0) out.project = n;
    if (typeof search.folder === "string" && search.folder !== "") out.folder = search.folder;
    return out;
  },
  loader: () => preloadEditor(),
  component: NewPage,
});

function NewPage() {
  const { project, folder } = Route.useSearch();
  // Remount on ?project= / ?folder= change so the preselection applies.
  return (
    <NewDocumentEditor
      key={`${project ?? 0}:${folder ?? ""}`}
      defaultProjectId={project}
      defaultFolder={folder}
    />
  );
}
