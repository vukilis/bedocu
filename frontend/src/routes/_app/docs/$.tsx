import { createFileRoute, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef } from "react";
import {
  DocumentNotFound,
  DocumentScreen,
  DocumentSkeleton,
} from "@/features/documents/DocumentScreen";
import { documentLink } from "@/features/documents/links";
import { preloadEditor, preloadPreview } from "@/features/editor/preload";
import { categoriesQueryOptions, useCategories, useCategoryDocuments } from "@/lib/api/categories";
import { isApiError } from "@/lib/api/client";
import {
  documentQueryOptions,
  useDocument,
  useResolveDocumentPath,
  viewOnlyDocument,
} from "@/lib/api/documents";
import { parseDocumentPath } from "@/lib/doc-path";

// /docs/<category>/[<folder>/...]<doc>: an open note's URL (read view, or the
// editor with ?edit=true). Links from the app carry the note's id in history
// state; a pasted or reloaded URL without it is resolved on the client from
// the categories and documents the user can see, then (an old path from
// before a rename or move) by the server; a path into a hidden category is
// "not found", like /d/<id>. Once the note is known the URL
// follows it: a rename or move replaces the entry with the new path.

interface DocumentSearch {
  /** Editor instead of the default read view. */
  edit?: true;
}

export const Route = createFileRoute("/_app/docs/$")({
  validateSearch: (search: Record<string, unknown>): DocumentSearch =>
    search.edit === true || search.edit === "true" || search.edit === 1 ? { edit: true } : {},
  loaderDeps: ({ search }) => ({ edit: search.edit === true }),
  // Start loading while the route chunk loads; the component handles pending/errors.
  loader: ({ context, location, deps }) => {
    const qc = context.queryClient;
    void qc.prefetchQuery(categoriesQueryOptions);
    const id = location.state.docId;
    if (id) void qc.prefetchQuery(documentQueryOptions(id));
    // Only the editor needs Monaco; the read view needs just the preview chunk.
    if (deps.edit) preloadEditor();
    else preloadPreview();
  },
  component: DocumentPathPage,
});

/**
 * The note id that history state carries for the entry this match renders,
 * and whether the router is still on that entry. While the router moves to
 * another location (e.g. "/" from the logo) the old match stays on screen
 * until the new one loads, but the router's location is already the new one:
 * reading its state then would re-resolve the note, and the URL sync below
 * would navigate straight back here. So while the location isn't this
 * match's, the last value is kept and `current` is false.
 */
function useEntryDocId(): { docId: number | undefined; current: boolean } {
  const matchPath = Route.useMatch({ select: (m) => m.pathname });
  const current = useRouterState({ select: (s) => s.location.pathname === matchPath });
  const docId = useRouterState({ select: (s) => s.location.state.docId });
  const last = useRef(docId);
  if (current) last.current = docId;
  return { docId: current ? docId : last.current, current };
}

function DocumentPathPage() {
  const { _splat = "" } = Route.useParams();
  const stateId = useEntryDocId().docId;
  if (stateId) return <DocumentAt id={stateId} splat={_splat} />;
  return <ResolvePath splat={_splat} />;
}

/**
 * No id in history state (pasted link, new tab): look the path up in the
 * visible categories and their documents; if no note is there now, ask the
 * server, which also knows paths from before a rename or move.
 */
function ResolvePath({ splat }: { splat: string }) {
  const loc = parseDocumentPath(splat);
  const categories = useCategories();
  const category = loc ? categories.data?.find((c) => c.slug === loc.category) : undefined;
  const docs = useCategoryDocuments(category?.id ?? 0, { enabled: category !== undefined });
  const doc = loc
    ? docs.data?.find((d) => d.folder === loc.folder && d.slug === loc.slug)
    : undefined;
  const missing = loc !== null && categories.isSuccess && (!category || (docs.isSuccess && !doc));
  const old = useResolveDocumentPath(splat, missing);

  if (!loc) return <DocumentNotFound />;
  if (categories.isPending) return <DocumentSkeleton />;
  if (categories.isError) return <DocumentNotFound error />;
  if (category && docs.isPending) return <DocumentSkeleton />;
  if (category && docs.isError) return <DocumentNotFound error />;
  if (doc) return <DocumentAt id={doc.id} splat={splat} />;
  // An old path: the note is shown, then the URL follows it to its current path.
  if (old.isPending) return <DocumentSkeleton />;
  if (old.isError) {
    return <DocumentNotFound error={!(isApiError(old.error) && old.error.status === 404)} />;
  }
  return <DocumentAt id={old.data.id} splat={splat} />;
}

function DocumentAt({ id, splat }: { id: number; splat: string }) {
  const { edit } = Route.useSearch();
  const navigate = Route.useNavigate();
  const { docId: stateId, current } = useEntryDocId();
  const doc = useDocument(id);
  const categories = useCategories();

  // The path the note lives at now (a view-only note's 403 body carries it).
  const summary = doc.data ?? viewOnlyDocument(doc.error);
  const categorySlug = summary
    ? categories.data?.find((c) => c.id === summary.category_id)?.slug
    : undefined;
  useEffect(() => {
    // Leaving this page: never pull the router back to the note.
    if (!current || !summary || categorySlug === undefined) return;
    const link = documentLink(summary, categorySlug, edit);
    if (link.params._splat === splat && stateId === summary.id) return;
    // Same route, so the screen (and an open editor) stays mounted.
    void navigate({ ...link, hash: true, replace: true, resetScroll: false });
  }, [current, summary, categorySlug, edit, splat, stateId, navigate]);

  return (
    <DocumentScreen
      id={id}
      edit={edit === true}
      onEdit={() =>
        void navigate({ search: { edit: true }, state: (s) => s, hash: true, replace: true })
      }
    />
  );
}
