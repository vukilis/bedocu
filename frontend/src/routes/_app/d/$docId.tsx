import { createFileRoute, notFound, redirect } from "@tanstack/react-router";
import { DocumentScreen } from "@/features/documents/DocumentScreen";
import { documentLink } from "@/features/documents/links";
import { categoriesQueryOptions } from "@/lib/api/categories";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import type { DocumentSummary } from "@/lib/api/types";

// /d/<id>: the stable link to a note (search hits, archive, attachments,
// shares). It redirects to the note's readable path, /docs/<category>/
// [<folder>/...]<doc>, which is what the address bar shows. Only a note that
// can't be shown there (not found, load error) renders here.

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
  loader: async ({ context, params, deps }) => {
    const id = parseId(params.docId);
    if (id === null) throw notFound();
    const qc = context.queryClient;
    // A view-only note has no data, but its 403 body carries the location.
    let doc: DocumentSummary | null;
    try {
      doc = await qc.ensureQueryData(documentQueryOptions(id));
    } catch (err) {
      doc = viewOnlyDocument(err);
    }
    const categories = doc
      ? await qc.ensureQueryData(categoriesQueryOptions).catch(() => null)
      : null;
    const category = categories?.find((c) => c.id === doc?.category_id);
    if (doc && category) {
      throw redirect({ ...documentLink(doc, category.slug, deps.edit), replace: true });
    }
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
