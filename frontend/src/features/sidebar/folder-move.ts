// Pure rules for moving a folder (POST /collections/{id}/folders/move) and
// for naming a new one. Folders are paths inside a collection, e.g. "api/v2".

/** A folder somewhere: its collection and path inside it ("" = the collection root). */
export interface FolderPlace {
  collectionId: number;
  folder: string;
}

/** The parent of a folder path: "a/b" → "a", "a" → "". */
export function parentFolder(folder: string): string {
  const cut = folder.lastIndexOf("/");
  return cut < 0 ? "" : folder.slice(0, cut);
}

/** A folder path's last segment: "a/b" → "b". */
export function lastSegment(folder: string): string {
  return folder.slice(folder.lastIndexOf("/") + 1);
}

/** Joins a parent folder and a (possibly nested) name; empty segments dropped. */
export function joinFolder(parent: string, name: string): string {
  return [...parent.split("/"), ...name.split("/")]
    .map((s) => s.trim())
    .filter(Boolean)
    .join("/");
}

/** Where a folder lands when moved under parent: parent/<its last segment>. */
export function movedFolderPath(folder: string, parent: string): string {
  return joinFolder(parent, lastSegment(folder));
}

/** Is `folder` the folder `ancestor` itself or somewhere below it? */
export function isWithinFolder(folder: string, ancestor: string): boolean {
  return folder === ancestor || folder.startsWith(`${ancestor}/`);
}

/**
 * Why the folder `src` can't be moved under `parent`, or null if it can:
 * "self" (into itself or one of its sub-folders) or "unchanged" (already
 * there). Other collections take any parent; the server checks the rest.
 */
export function folderMoveProblem(
  src: FolderPlace,
  parent: FolderPlace,
): "self" | "unchanged" | null {
  if (src.collectionId !== parent.collectionId) return null;
  const p = joinFolder(parent.folder, "");
  if (isWithinFolder(p, src.folder)) return "self";
  if (p === parentFolder(src.folder)) return "unchanged";
  return null;
}
