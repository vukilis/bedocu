import { createFileRoute, notFound } from "@tanstack/react-router";
import { DocumentScreen } from "@/features/documents/DocumentScreen";
import { preloadEditor, preloadPreview } from "@/features/editor/preload";
import { documentQueryOptions } from "@/lib/api/documents";

// docId is a plain string param (links pass { docId: String(id) }); parsed here.
function parseId(docId: string): number | null {
  const id = Number(docId);
  return Number.isSafeInteger(id) && id > 0 ? id : null;
}

interface DocumentSearch {
  /** Editor instead of the default read view. */
  edit?: true;
}

export const Route = createFileRoute("/_app/d/$docId")({
  validateSearch: (search: Record<string, unknown>): DocumentSearch =>
    search.edit === true || search.edit === "true" || search.edit === 1 ? { edit: true } : {},
  loaderDeps: ({ search }) => ({ edit: search.edit === true }),
  // Start loading while the route chunk loads; the component handles pending/errors.
  loader: ({ context, params, deps }) => {
    const id = parseId(params.docId);
    if (id === null) throw notFound();
    void context.queryClient.prefetchQuery(documentQueryOptions(id));
    // Only the editor needs Monaco; the read view needs just the preview chunk.
    if (deps.edit) preloadEditor();
    else preloadPreview();
  },
  component: DocumentPage,
});

function DocumentPage() {
  const { docId } = Route.useParams();
  const { edit } = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <DocumentScreen
      id={parseId(docId) ?? 0}
      edit={edit === true}
      onEdit={() => void navigate({ search: { edit: true }, replace: true })}
    />
  );
}
