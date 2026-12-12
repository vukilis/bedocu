// Pure logic of the note location picker (project → collection → folder).
import type { Collection, DocumentLocation, Project } from "@/lib/api/types";

/**
 * A location being picked: like DocumentLocation, but the project may not be
 * chosen yet (a new note before the projects load).
 */
export type PickedLocation = Omit<DocumentLocation, "project_id"> & {
  project_id: number | null;
};

/** Another project: its root (collections and folders belong to one project). */
export function withProject(loc: PickedLocation, projectId: number): PickedLocation {
  if (projectId === loc.project_id) return loc;
  return { project_id: projectId, collection_id: null, folder: "" };
}

/** Another collection (null = the project root): its root (folders belong to one collection). */
export function withCollection(loc: PickedLocation, collectionId: number | null): PickedLocation {
  if (collectionId === loc.collection_id) return loc;
  return { ...loc, collection_id: collectionId, folder: "" };
}

/** A typed folder; ignored at the project root, where folders can't exist. */
export function withFolder(loc: PickedLocation, folder: string): PickedLocation {
  if (loc.collection_id === null) return loc.folder === "" ? loc : { ...loc, folder: "" };
  return { ...loc, folder };
}

/**
 * A typed folder roughly as the server stores it, to spot an unchanged place:
 * segments trimmed, empty ones dropped ("/api/ v2/" → "api/v2"). The server
 * also slugifies each segment.
 */
export function normalizeFolder(folder: string): string {
  return folder
    .split("/")
    .map((s) => s.trim())
    .filter(Boolean)
    .join("/");
}

/** Both name the same place (the folder compared as normalizeFolder sees it). */
export function sameLocation(a: PickedLocation, b: PickedLocation): boolean {
  return (
    a.project_id === b.project_id &&
    a.collection_id === b.collection_id &&
    normalizeFolder(a.folder) === normalizeFolder(b.folder)
  );
}

/**
 * Folder suggestions for one collection: every folder of its notes and each
 * of their parents ("api/v2" → "api", "api/v2"), sorted. None at the project root.
 */
export function folderSuggestions(
  docs: readonly { collection_id: number | null; folder: string }[] | undefined,
  collectionId: number | null,
): string[] {
  if (collectionId === null || !docs) return [];
  const all = new Set<string>();
  for (const d of docs) {
    if (d.collection_id !== collectionId || !d.folder) continue;
    const parts = d.folder.split("/");
    for (let i = 1; i <= parts.length; i++) all.add(parts.slice(0, i).join("/"));
  }
  return [...all].sort();
}

/**
 * Can the user write at a location? The project root follows the project's
 * flag; a collection (and its folders) its own effective flag, which a
 * collection override may narrow or widen. A collection not in the list
 * (not loaded yet) falls back to the project's.
 */
export function canWriteAt(
  project: Pick<Project, "can_write"> | undefined,
  collections: readonly Pick<Collection, "id" | "can_write">[] | undefined,
  collectionId: number | null,
): boolean {
  if (!project) return false;
  if (collectionId === null) return project.can_write;
  return collections?.find((c) => c.id === collectionId)?.can_write ?? project.can_write;
}
