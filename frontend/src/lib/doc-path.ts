// Readable note URLs: /docs/<project-slug>/[<collection-slug>/[<folder>/...]]<doc-slug>,
// the same path as the file under notes/ (without ".md"). Project slugs are
// unique globally and a document's path is unique, so a path names one note.
// It is what the address bar shows for an open note; unlike /d/<id>, it
// changes when the note is renamed or moved.
//
// The part between the project and the note is the note's `dir`: the
// directory relative to the project, [<collection-slug>/][<folder>] (a
// folder only exists inside a collection). The URL alone can't tell a
// collection from a folder; that takes the document list (see `dir` on
// DocumentSummary).

export const DOCS_PREFIX = "/docs/";

/** A note's readable path, split up. */
export interface DocumentPathParts {
  project: string;
  /** Directory relative to the project ("" = its root), e.g. "guide/api/v2". */
  dir: string;
  slug: string;
}

/**
 * A note's directory relative to its project: the collection's slug, then
 * the folder inside it. locationDir("guide", "api/v2") → "guide/api/v2";
 * no collection (the project root) → "".
 */
export function locationDir(collectionSlug: string | null | undefined, folder: string): string {
  if (!collectionSlug) return "";
  return folder ? `${collectionSlug}/${folder}` : collectionSlug;
}

function segments({ project, dir, slug }: DocumentPathParts): string[] {
  return [project, ...(dir ? dir.split("/") : []), slug];
}

/** "/docs/projekat/guide/api/plan-rada" for a note in dir "guide/api" of project "projekat". */
export function documentPath(loc: DocumentPathParts): string {
  return DOCS_PREFIX + segments(loc).map(encodeURIComponent).join("/");
}

/** The /docs/$ route's splat param ("projekat/guide/api/plan-rada"); the router encodes it. */
export function documentSplat(loc: DocumentPathParts): string {
  return segments(loc).join("/");
}

/**
 * Parses the part after /docs/ ("projekat/guide/api/plan-rada", optionally
 * ending in ".md" as on disk). Returns null if it can't name a note.
 */
export function parseDocumentPath(splat: string): DocumentPathParts | null {
  let segments: string[];
  try {
    segments = splat.split("/").filter(Boolean).map(decodeURIComponent);
  } catch {
    return null; // malformed %-escape
  }
  const [project, ...rest] = segments;
  const doc = rest.pop()?.replace(/\.md$/i, "");
  if (project === undefined || doc === undefined) return null;
  const slug = /^[a-z0-9-]+$/;
  if (![project, ...rest, doc].every((s) => slug.test(s))) return null;
  return { project, dir: rest.join("/"), slug: doc };
}

/**
 * The note of a project's document list that a parsed path names: same dir
 * and slug (the project is matched by the caller). Undefined if none is
 * there now (maybe an old path: ask the server).
 */
export function findDocumentAt<T extends { dir: string; slug: string }>(
  docs: readonly T[] | undefined,
  loc: Pick<DocumentPathParts, "dir" | "slug">,
): T | undefined {
  return docs?.find((d) => d.dir === loc.dir && d.slug === loc.slug);
}
