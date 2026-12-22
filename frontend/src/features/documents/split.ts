// Split view (v8.0.0): the read view of a second note beside the current one.
// The left pane is the route's note (/docs/<path>), the right one the
// `?split=<id>` search param; `?pane=right` marks the right pane as the
// selected one (absent = the left). Pure helpers, no React.

export type Pane = "left" | "right";

/** Search params of the /docs/$ route (and /d/$docId, which passes split on). */
export interface DocumentSearch {
  /** Editor instead of the default read view. */
  edit?: true;
  /** The note shown in the right pane. */
  split?: number;
  /** The selected pane; only "right" is written (absent = left). */
  pane?: "right";
  /** Present (v8.0.0): "1" = present the note here, "watch" = watch its live presentation. */
  present?: PresentParam;
}

export type PresentParam = "1" | "watch";

function positiveId(v: unknown): number | undefined {
  const n = typeof v === "number" ? v : typeof v === "string" ? Number(v) : Number.NaN;
  return Number.isSafeInteger(n) && n > 0 ? n : undefined;
}

/** validateSearch of the document routes: keeps only valid values. */
export function parseDocumentSearch(search: Record<string, unknown>): DocumentSearch {
  const out: DocumentSearch = {};
  if (search.edit === true || search.edit === "true" || search.edit === 1) out.edit = true;
  const split = positiveId(search.split);
  if (split !== undefined) {
    out.split = split;
    if (search.pane === "right") out.pane = "right";
  }
  // The router parses ?present=1 as a number.
  const present = search.present;
  if (present === "watch") out.present = "watch";
  else if (present === 1 || present === "1" || present === true) out.present = "1";
  return out;
}

/** The selected pane while split view is open, else null (also in the editor). */
export function activePane(search: DocumentSearch): Pane | null {
  if (search.split === undefined || search.edit) return null;
  return search.pane === "right" ? "right" : "left";
}

/** Search params with `pane` selected (split unchanged). */
export function withPane(search: DocumentSearch, pane: Pane): DocumentSearch {
  const { pane: _, ...rest } = search;
  return pane === "right" ? { ...rest, pane: "right" } : rest;
}

/** Search params with the split closed (the left note stays). */
export function withoutSplit(search: DocumentSearch): DocumentSearch {
  const { split: _s, pane: _p, ...rest } = search;
  return rest;
}

/** Search params that show `id` in the right pane and select it. */
export function withSplit(search: DocumentSearch, id: number): DocumentSearch {
  const { edit: _, ...rest } = search;
  return { ...rest, split: id, pane: "right" };
}

/**
 * The split part of the search (right note and selected pane), to keep across
 * a navigation. Kept in the editor too, so leaving it returns to split view.
 */
export function keepSplit(search: DocumentSearch): Pick<DocumentSearch, "split" | "pane"> {
  if (search.split === undefined) return {};
  return search.pane === "right" ? { split: search.split, pane: "right" } : { split: search.split };
}

/**
 * Search params that open the editor of the note in `pane` while split view
 * stays in the URL: the editor fills the page, and leaving it (withoutEdit)
 * shows both panes again. The right pane's note is edited on the left note's
 * path, marked by `pane=right`.
 */
export function withEdit(search: DocumentSearch, pane: Pane): DocumentSearch {
  const { present: _, ...rest } = withPane(search, pane);
  return { ...rest, edit: true };
}

/** The present param, to keep across a navigation of the same note (URL follows a rename). */
export function keepPresent(search: DocumentSearch): Pick<DocumentSearch, "present"> {
  return search.present ? { present: search.present } : {};
}

/** Search params with present mode set (or dropped with null). */
export function withPresent(search: DocumentSearch, present: PresentParam | null): DocumentSearch {
  const { present: _, ...rest } = search;
  return present ? { ...rest, present } : rest;
}

/** Search params of the read view (the editor closed, split view kept). */
export function withoutEdit(search: DocumentSearch): DocumentSearch {
  const { edit: _, ...rest } = search;
  return rest;
}

/** In the editor with split view open: the id of the note being edited, else null. */
export function editedSplitNote(search: DocumentSearch, leftId: number): number | null {
  if (!search.edit || search.split === undefined) return null;
  return search.pane === "right" ? search.split : leftId;
}

/** An in-app note link found in a rendered note. */
export type NoteHref =
  | { kind: "id"; id: number; hash: string }
  | { kind: "path"; splat: string; hash: string };

/**
 * Parses an in-app note link (`/d/<id>` or `/docs/<path>`, optional query and
 * hash). Null for other links, malformed ones and editor links (`edit=true`),
 * which keep normal navigation.
 */
export function parseNoteHref(href: string): NoteHref | null {
  const hashAt = href.indexOf("#");
  const hash = hashAt >= 0 ? href.slice(hashAt) : "";
  const noHash = hashAt >= 0 ? href.slice(0, hashAt) : href;
  const queryAt = noHash.indexOf("?");
  const path = queryAt >= 0 ? noHash.slice(0, queryAt) : noHash;
  const query = new URLSearchParams(queryAt >= 0 ? noHash.slice(queryAt + 1) : "");
  const edit = query.get("edit");
  if (edit === "true" || edit === "1") return null;
  const d = /^\/d\/([^/]+)\/?$/.exec(path);
  if (d) {
    const id = positiveId(d[1]);
    return id === undefined ? null : { kind: "id", id, hash };
  }
  if (!path.startsWith("/docs/")) return null;
  let splat: string;
  try {
    splat = path
      .slice("/docs/".length)
      .split("/")
      .filter(Boolean)
      .map(decodeURIComponent)
      .join("/");
  } catch {
    return null; // malformed %-escape
  }
  return splat ? { kind: "path", splat, hash } : null;
}

/** `href` with the given search params set (before its hash; other params kept). */
export function hrefWithSearch(href: string, params: Record<string, string | number>): string {
  const hashAt = href.indexOf("#");
  const hash = hashAt >= 0 ? href.slice(hashAt) : "";
  const noHash = hashAt >= 0 ? href.slice(0, hashAt) : href;
  const queryAt = noHash.indexOf("?");
  const path = queryAt >= 0 ? noHash.slice(0, queryAt) : noHash;
  const query = new URLSearchParams(queryAt >= 0 ? noHash.slice(queryAt + 1) : "");
  for (const [k, v] of Object.entries(params)) query.set(k, String(v));
  const qs = query.toString();
  return `${path}${qs ? `?${qs}` : ""}${hash}`;
}
