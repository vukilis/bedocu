import type { LinkMarker, VersionSummary } from "@/lib/api/types";

/** One row of the version history list, newest first. */
export type HistoryEntry =
  | {
      kind: "version";
      version: VersionSummary /** Position among the versions (0 = newest). */;
      index: number;
    }
  | { kind: "links"; marker: LinkMarker }
  | { kind: "external"; at: number };

function entryTime(e: HistoryEntry): number {
  switch (e.kind) {
    case "version":
      return e.version.created_at;
    case "links":
      return e.marker.at;
    case "external":
      return e.at;
  }
}

/**
 * Merges the loaded versions with the link-rewrite markers and the
 * "edited outside bedocu" boundaries, newest first. An outside edit shows up
 * where it happened: before (older than) the first version saved after it,
 * or on top while the note hasn't been saved since (docExternalAt).
 */
export function historyEntries(
  versions: VersionSummary[],
  markers: LinkMarker[],
  docExternalAt?: number | null,
): HistoryEntry[] {
  const out: HistoryEntry[] = versions.map((version, index) => ({
    kind: "version",
    version,
    index,
  }));
  for (const marker of markers) out.push({ kind: "links", marker });
  const seen = new Set<number>();
  const external = (at: number | null | undefined) => {
    if (at == null || seen.has(at)) return;
    seen.add(at);
    out.push({ kind: "external", at });
  };
  external(docExternalAt);
  for (const v of versions) external(v.external_edit_at);
  // Stable sort: versions keep their server order on equal times.
  return out
    .map((e, i) => ({ e, i }))
    .sort((a, b) => entryTime(b.e) - entryTime(a.e) || a.i - b.i)
    .map(({ e }) => e);
}

const TARGET_LABEL: Record<LinkMarker["target_type"], string> = {
  document: "Note",
  folder: "Folder",
  collection: "Collection",
  project: "Project",
};

/** "Links updated: Folder “api” renamed". */
export function linkMarkerLabel(m: LinkMarker): string {
  const what = TARGET_LABEL[m.target_type] ?? "Item";
  const name = m.name ? ` “${m.name}”` : "";
  return `Links updated: ${what}${name} ${m.reason === "move" ? "moved" : "renamed"}`;
}
