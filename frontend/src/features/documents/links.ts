import { useParams, useRouterState } from "@tanstack/react-router";
import { DOCS_PREFIX, documentSplat } from "@/lib/doc-path";
import type { DocumentSearch } from "./split";

interface LinkableDocument {
  id: number;
  /** Directory relative to the project: [<collection>/][<folder>]. */
  dir: string;
  slug: string;
}

/**
 * Router options for a note at its readable path
 * (/docs/<project>/[<collection>/[<folder>/...]]<doc>, `?edit=true` for the editor). The id
 * rides along in history state, so the entry still opens the note after a
 * rename or move, and the open page can follow it to the new path.
 */
export function documentLink(doc: LinkableDocument, projectSlug: string, edit = false) {
  const search: { edit?: true } = edit ? { edit: true } : {};
  return {
    to: "/docs/$" as const,
    params: {
      _splat: documentSplat({ project: projectSlug, dir: doc.dir, slug: doc.slug }),
    },
    search,
    state: { docId: doc.id },
  };
}

/**
 * The note on screen: the /d/<id> param, or the id a /docs/... entry carries
 * in history state (set once the path is resolved).
 */
export function useActiveDocumentId(): number | undefined {
  const { docId } = useParams({ strict: false });
  const stateId = useRouterState({
    select: (s) =>
      s.location.pathname.startsWith(DOCS_PREFIX) ? s.location.state.docId : undefined,
  });
  // Split view: the right pane's note is edited on the left note's path.
  const splitEdited = useRouterState({
    select: (s) => {
      const q = s.location.search as DocumentSearch;
      return q.edit && q.pane === "right" ? q.split : undefined;
    },
  });
  const id = splitEdited ?? (docId !== undefined ? Number(docId) : stateId);
  return id !== undefined && Number.isSafeInteger(id) && id > 0 ? id : undefined;
}
