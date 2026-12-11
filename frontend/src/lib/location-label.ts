// Where a note lives, as text: "Project / Collection / a / b". A note sits at
// the project root (no collection, folder ""), at a collection root, or in a
// folder inside a collection (v2.0.0 hierarchy Project → Collection → Folder).

export interface LocationParts {
  /** Left out when unknown (e.g. the projects aren't loaded yet). */
  projectName?: string;
  /** "" or null/undefined = the project root. */
  collectionName?: string | null;
  /** Slug path inside the collection ("" = its root), e.g. "api/v2". */
  folder?: string;
}

/** The location's segments: project, collection, then each folder level. Empty parts are skipped. */
export function locationSegments({ projectName, collectionName, folder }: LocationParts): string[] {
  const out: string[] = [];
  if (projectName) out.push(projectName);
  if (collectionName) out.push(collectionName);
  if (folder) for (const s of folder.split("/")) if (s) out.push(s);
  return out;
}

/** "Project / Collection / a / b"; "Project" at the project root. */
export function locationLabel(parts: LocationParts, sep = " / "): string {
  return locationSegments(parts).join(sep);
}
