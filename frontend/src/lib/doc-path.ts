// Readable note URLs: /docs/<category-slug>/[<folder>/...]<doc-slug>, the
// same path as the file under notes/ (without ".md"). Category slugs are
// unique globally and a document slug is unique per (category, folder), so a
// path names one note. It is what the address bar shows for an open note;
// unlike /d/<id>, it changes when the note is renamed or moved.

export const DOCS_PREFIX = "/docs/";

export interface DocumentLocation {
  category: string;
  /** Slug path inside the category ("" = root), e.g. "api/v2". */
  folder: string;
  slug: string;
}

function segments({ category, folder, slug }: DocumentLocation): string[] {
  return [category, ...(folder ? folder.split("/") : []), slug];
}

/** "/docs/projekat/api/v2/plan-rada" for a note in folder "api/v2" of category "projekat". */
export function documentPath(loc: DocumentLocation): string {
  return DOCS_PREFIX + segments(loc).map(encodeURIComponent).join("/");
}

/** The /docs/$ route's splat param ("projekat/api/v2/plan-rada"); the router encodes it. */
export function documentSplat(loc: DocumentLocation): string {
  return segments(loc).join("/");
}

/**
 * Parses the part after /docs/ ("projekat/api/v2/plan-rada", optionally ending
 * in ".md" as on disk). Returns null if it can't name a note.
 */
export function parseDocumentPath(splat: string): DocumentLocation | null {
  let segments: string[];
  try {
    segments = splat.split("/").filter(Boolean).map(decodeURIComponent);
  } catch {
    return null; // malformed %-escape
  }
  const [category, ...rest] = segments;
  const doc = rest.pop()?.replace(/\.md$/i, "");
  if (category === undefined || doc === undefined) return null;
  const slug = /^[a-z0-9-]+$/;
  if (![category, ...rest, doc].every((s) => slug.test(s))) return null;
  return { category, folder: rest.join("/"), slug: doc };
}
