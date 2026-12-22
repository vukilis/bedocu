import { describe, expect, it } from "vitest";
import type { LinkMarker, VersionSummary } from "@/lib/api/types";
import { historyEntries, linkMarkerLabel } from "./version-entries";

const v = (id: number, at: number, external?: number): VersionSummary => ({
  id,
  document_id: 1,
  version: id,
  title: "T",
  size_bytes: 1,
  created_at: at,
  created_by: null,
  external_edit_at: external ?? null,
});
const m = (at: number, over: Partial<LinkMarker> = {}): LinkMarker => ({
  at,
  reason: "rename",
  target_type: "document",
  name: "Guide",
  from: "a/guide.md",
  to: "a/manual.md",
  user: null,
  ...over,
});

describe("historyEntries", () => {
  it("merges markers and outside edits between versions, newest first", () => {
    const got = historyEntries([v(3, 300, 250), v(2, 200), v(1, 100)], [m(150)], 400);
    expect(
      got.map((e) =>
        e.kind === "version"
          ? `v${e.version.id}`
          : `${e.kind}@${e.kind === "links" ? e.marker.at : e.at}`,
      ),
    ).toEqual(["external@400", "v3", "external@250", "v2", "links@150", "v1"]);
  });

  it("keeps the version index and dedups the same outside edit", () => {
    const got = historyEntries([v(2, 200, 150)], [], 150);
    expect(got).toHaveLength(2);
    expect(got[0]).toMatchObject({ kind: "version", index: 0 });
  });
});

describe("linkMarkerLabel", () => {
  it("names what changed", () => {
    expect(linkMarkerLabel(m(1))).toBe("Links updated: Note “Guide” renamed");
    expect(linkMarkerLabel(m(1, { target_type: "folder", reason: "move", name: "api" }))).toBe(
      "Links updated: Folder “api” moved",
    );
  });
});
