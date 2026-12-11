import { createFileRoute } from "@tanstack/react-router";
import { NewDocumentEditor } from "@/features/documents/DocumentEditor";
import { preloadEditor } from "@/features/editor/preload";
import { collectionsQueryOptions } from "@/lib/api/collections";

interface NewSearch {
  /** Preselected project id. */
  project?: number;
  /** Preselected collection id inside ?project= (omitted: the project root). */
  collection?: number;
  /** Preselected folder inside the collection, e.g. "api/v2". */
  folder?: string;
}

export const Route = createFileRoute("/_app/new")({
  validateSearch: (search: Record<string, unknown>): NewSearch => {
    const out: NewSearch = {};
    const n = Number(search.project);
    if (Number.isInteger(n) && n > 0) out.project = n;
    const c = Number(search.collection);
    if (Number.isInteger(c) && c > 0) out.collection = c;
    if (typeof search.folder === "string" && search.folder !== "") out.folder = search.folder;
    return out;
  },
  loaderDeps: ({ search }) => ({ project: search.project, collection: search.collection }),
  loader: ({ context, deps }) => {
    // ?collection= is applied once the project's collections confirm it: start loading them.
    if (deps.project !== undefined && deps.collection !== undefined) {
      void context.queryClient.prefetchQuery(collectionsQueryOptions(deps.project));
    }
    return preloadEditor();
  },
  component: NewPage,
});

function NewPage() {
  const { project, collection, folder } = Route.useSearch();
  // Remount on ?project= / ?collection= / ?folder= change so the preselection applies.
  return (
    <NewDocumentEditor
      key={`${project ?? 0}:${collection ?? 0}:${folder ?? ""}`}
      defaultProjectId={project}
      defaultCollectionId={collection}
      defaultFolder={folder}
    />
  );
}
