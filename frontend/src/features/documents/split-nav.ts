// Split view navigation: who opens what in which pane. The state is the
// /docs/$ search (`split`, `pane`, see split.ts); everything here reads it
// from the router and writes it with replace/push navigations, so Back and
// a reload keep the split.
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams, useRouter, useRouterState } from "@tanstack/react-router";
import { useCallback, useMemo } from "react";
import { api } from "@/lib/api/client";
import { queryKeys } from "@/lib/api/keys";
import { DOCS_PREFIX } from "@/lib/doc-path";
import { documentLink } from "./links";
import {
  activePane,
  type DocumentSearch,
  type Pane,
  parseDocumentSearch,
  withEdit,
  withoutSplit,
  withPane,
  withSplit,
} from "./split";

/** The open split (right note and selected pane) on a /docs/... read view, else null. */
export function useSplitState(): { split: number; pane: Pane } | null {
  const split = useRouterState({
    select: (s) => {
      if (!s.location.pathname.startsWith(DOCS_PREFIX)) return undefined;
      const search = parseDocumentSearch(s.location.search as Record<string, unknown>);
      return activePane(search) === null ? undefined : search.split;
    },
  });
  const pane = useRouterState({
    select: (s) =>
      activePane(parseDocumentSearch(s.location.search as Record<string, unknown>)) ?? "left",
  });
  return split === undefined ? null : { split, pane };
}

/** Navigations of the split view (all keep the path, history state and hash). */
export function useSplitNavigate() {
  const navigate = useNavigate();
  const update = useCallback(
    (fn: (s: DocumentSearch) => DocumentSearch, replace: boolean) =>
      void navigate({
        to: ".",
        search: (prev: Record<string, unknown>) => fn(parseDocumentSearch(prev)),
        state: (s) => s,
        hash: true,
        replace,
        resetScroll: false,
      }),
    [navigate],
  );
  const select = useCallback((pane: Pane) => update((s) => withPane(s, pane), true), [update]);
  const openRight = useCallback((id: number) => update((s) => withSplit(s, id), false), [update]);
  const closeRight = useCallback(() => update(withoutSplit, false), [update]);
  // The editor of a pane's note; split view stays in the URL for the way back.
  const edit = useCallback((pane: Pane) => update((s) => withEdit(s, pane), true), [update]);
  const closeLeft = useCallback(
    (rightId: number) => void navigate({ to: "/d/$docId", params: { docId: String(rightId) } }),
    [navigate],
  );
  const openLeft = useCallback(
    (id: number, split: number) =>
      void navigate({ to: "/d/$docId", params: { docId: String(id) }, search: { split } }),
    [navigate],
  );
  return useMemo(
    () => ({
      /** Selects a pane. */
      select,
      /** Shows a note in the right pane and selects it (a new history entry). */
      openRight,
      edit,
      /** Closes the right pane; the left note becomes the normal read view. */
      closeRight,
      /** Closes the left pane: the right note becomes the normal read view. */
      closeLeft,
      /** Opens a note in the left pane, keeping the right one. */
      openLeft,
    }),
    [select, openRight, edit, closeRight, closeLeft, openLeft],
  );
}

/**
 * Opens a note from the search palette: into the selected pane while split
 * view is open, else as usual (/d/<id> redirects to its path).
 */
export function useOpenNote(): (id: number) => void {
  const router = useRouter();
  const navigate = useNavigate();
  const nav = useSplitNavigate();
  return useCallback(
    (id: number) => {
      const loc = router.state.location;
      const search = parseDocumentSearch(loc.search as Record<string, unknown>);
      const pane = loc.pathname.startsWith(DOCS_PREFIX) ? activePane(search) : null;
      if (pane === "right") nav.openRight(id);
      else if (pane === "left" && search.split !== undefined) nav.openLeft(id, search.split);
      else void navigate({ to: "/d/$docId", params: { docId: String(id) } });
    },
    [router, navigate, nav],
  );
}

interface SplitAwareLink {
  to: "/docs/$";
  params: { _splat: string };
  search: DocumentSearch;
  state: { docId?: number };
}

/**
 * Router options of a sidebar note row: the note's own path, or, while split
 * view is open, the note in the selected pane (the other pane stays).
 */
export function useSplitDocLink(
  doc: Parameters<typeof documentLink>[0],
  projectSlug: string,
): SplitAwareLink {
  const split = useSplitState();
  const { _splat } = useParams({ strict: false });
  const stateId = useRouterState({ select: (s) => s.location.state.docId });
  const link = documentLink(doc, projectSlug);
  if (!split) return link;
  if (split.pane === "left") return { ...link, search: { split: split.split } };
  return {
    to: "/docs/$",
    params: { _splat: _splat ?? "" },
    search: withSplit({}, doc.id),
    state: { docId: stateId },
  };
}

/** The id of the note a readable path names now (or last named), via the server. */
export function useResolveNotePath(): (splat: string) => Promise<number> {
  const qc = useQueryClient();
  return useCallback(
    (splat: string) =>
      qc
        .fetchQuery({
          queryKey: queryKeys.documentPath(splat),
          queryFn: ({ signal }) =>
            api.get<{ id: number }>(`documents/resolve?${new URLSearchParams({ path: splat })}`, {
              signal,
            }),
          retry: false,
        })
        .then((r) => r.id),
    [qc],
  );
}
