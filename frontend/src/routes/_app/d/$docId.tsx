import { createFileRoute, notFound, redirect } from "@tanstack/react-router";
import { DocumentScreen } from "@/features/documents/DocumentScreen";
import { documentLink } from "@/features/documents/links";
import {
  type DocumentSearch,
  keepPresent,
  keepSplit,
  parseDocumentSearch,
} from "@/features/documents/split";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { projectsQueryOptions } from "@/lib/api/projects";
import type { DocumentSummary } from "@/lib/api/types";

// /d/<id>: the stable link to a note (search hits, archive, attachments,
// shares). It redirects to the note's readable path, /docs/<project>/
// [<collection>/[<folder>/...]]<doc>, which is what the address bar shows. Only a note that
// can't be shown there (not found, load error) renders here.

// docId is a plain string param (links pass { docId: String(id) }); parsed here.
function parseId(docId: string): number | null {
  const id = Number(docId);
  return Number.isSafeInteger(id) && id > 0 ? id : null;
}

export const Route = createFileRoute("/_app/d/$docId")({
  // ?split=<id> (a note opened into the left pane of split view) and
  // ?present=1|follow (the follow link of a live presentation) are passed on.
  validateSearch: (search: Record<string, unknown>): DocumentSearch => parseDocumentSearch(search),
  loaderDeps: ({ search }) => ({
    edit: search.edit === true,
    split: { ...keepSplit(search), ...keepPresent(search) },
  }),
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
    const projects = doc ? await qc.ensureQueryData(projectsQueryOptions).catch(() => null) : null;
    const project = projects?.find((c) => c.id === doc?.project_id);
    if (doc && project) {
      const link = documentLink(doc, project.slug, deps.edit);
      throw redirect({ ...link, search: { ...link.search, ...deps.split }, replace: true });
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
