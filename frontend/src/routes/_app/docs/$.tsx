import { createFileRoute, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef } from "react";
import {
  DocumentNotFound,
  DocumentScreen,
  DocumentSkeleton,
} from "@/features/documents/DocumentScreen";
import { documentLink } from "@/features/documents/links";
import { SplitView } from "@/features/documents/SplitView";
import {
  activePane,
  type DocumentSearch,
  editedSplitNote,
  keepPresent,
  keepSplit,
  parseDocumentSearch,
  withEdit,
} from "@/features/documents/split";
import { preloadEditor, preloadPreview } from "@/features/editor/preload";
import { isApiError } from "@/lib/api/client";
import {
  documentQueryOptions,
  useDocument,
  useResolveDocumentPath,
  viewOnlyDocument,
} from "@/lib/api/documents";
import { projectsQueryOptions, useProjectDocuments, useProjects } from "@/lib/api/projects";
import { findDocumentAt, parseDocumentPath } from "@/lib/doc-path";

// /docs/<project>/[<collection>/[<folder>/...]]<doc>: an open note's URL (read view, or the
// editor with ?edit=true). Links from the app carry the note's id in history
// state; a pasted or reloaded URL without it is resolved on the client from
// the projects and documents the user can see, then (an old path from
// before a rename or move) by the server; a path into a hidden project is
// "not found", like /d/<id>. Once the note is known the URL
// follows it: a rename or move replaces the entry with the new path.

export const Route = createFileRoute("/_app/docs/$")({
  // ?edit=true: the editor; ?split=<id>[&pane=right]: split view (read view only).
  validateSearch: (search: Record<string, unknown>): DocumentSearch => parseDocumentSearch(search),
  loaderDeps: ({ search }) => ({ edit: search.edit === true }),
  // Start loading while the route chunk loads; the component handles pending/errors.
  loader: ({ context, location, deps }) => {
    const qc = context.queryClient;
    void qc.prefetchQuery(projectsQueryOptions);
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
 * visible projects and their documents; if no note is there now, ask the
 * server, which also knows paths from before a rename or move.
 */
function ResolvePath({ splat }: { splat: string }) {
  const loc = parseDocumentPath(splat);
  const projects = useProjects();
  const project = loc ? projects.data?.find((c) => c.slug === loc.project) : undefined;
  const docs = useProjectDocuments(project?.id ?? 0, { enabled: project !== undefined });
  const doc = loc ? findDocumentAt(docs.data, loc) : undefined;
  const missing = loc !== null && projects.isSuccess && (!project || (docs.isSuccess && !doc));
  const old = useResolveDocumentPath(splat, missing);

  if (!loc) return <DocumentNotFound />;
  if (projects.isPending) return <DocumentSkeleton />;
  if (projects.isError) return <DocumentNotFound error />;
  if (project && docs.isPending) return <DocumentSkeleton />;
  if (project && docs.isError) return <DocumentNotFound error />;
  if (doc) return <DocumentAt id={doc.id} splat={splat} />;
  // An old path: the note is shown, then the URL follows it to its current path.
  if (old.isPending) return <DocumentSkeleton />;
  if (old.isError) {
    return <DocumentNotFound error={!(isApiError(old.error) && old.error.status === 404)} />;
  }
  return <DocumentAt id={old.data.id} splat={splat} />;
}

function DocumentAt({ id, splat }: { id: number; splat: string }) {
  const search = Route.useSearch();
  const { edit } = search;
  const navigate = Route.useNavigate();
  const { docId: stateId, current } = useEntryDocId();
  const doc = useDocument(id);
  const projects = useProjects();

  // The path the note lives at now (a view-only note's 403 body carries it).
  const summary = doc.data ?? viewOnlyDocument(doc.error);
  const projectSlug = summary
    ? projects.data?.find((c) => c.id === summary.project_id)?.slug
    : undefined;
  useEffect(() => {
    // Leaving this page: never pull the router back to the note.
    if (!current || !summary || projectSlug === undefined) return;
    const link = documentLink(summary, projectSlug, edit);
    if (link.params._splat === splat && stateId === summary.id) return;
    // Same route, so the screen (and an open editor) stays mounted; an open
    // split view stays open.
    void navigate({
      ...link,
      search: (prev) => ({ ...link.search, ...keepSplit(prev), ...keepPresent(prev) }),
      hash: true,
      replace: true,
      resetScroll: false,
    });
  }, [current, summary, projectSlug, edit, splat, stateId, navigate]);

  // Split view stays in the URL while a pane's note is edited, so leaving
  // the editor shows both panes again; the right note is edited here too.
  const edited = editedSplitNote(search, id);
  const screen = (
    <DocumentScreen
      key={edited ?? id}
      id={edited ?? id}
      edit={edit === true}
      onEdit={() =>
        void navigate({
          search: (prev) => withEdit(prev, "left"),
          state: (s) => s,
          hash: true,
          replace: true,
        })
      }
    />
  );
  const pane = activePane(search);
  if (pane === null || search.split === undefined) return screen;
  return <SplitView leftId={id} rightId={search.split} pane={pane} left={screen} />;
}
