import { describe, expect, it } from "vitest";
import type { DocumentSummary } from "@/lib/api/types";
import { parseFolderPaths } from "./expanded";
import { buildFolderTree, folderAncestors, folderPaths } from "./folder-tree";

const doc = (id: number, folder: string, title = `doc ${id}`): DocumentSummary => ({
  id,
  category_id: 1,
  folder,
  title,
  slug: `doc-${id}`,
  version: 1,
  updated_at: 0,
  updated_by: null,
});

describe("buildFolderTree", () => {
  it("groups documents into nested, name-sorted folders and keeps document order", () => {
    const tree = buildFolderTree([
      doc(1, "", "A"),
      doc(2, "zeta"),
      doc(3, "api/v2"),
      doc(4, "api"),
      doc(5, "", "B"),
      doc(6, "api/auth"),
    ]);
    expect(tree.docs.map((d) => d.id)).toEqual([1, 5]);
    expect(tree.folders.map((f) => f.path)).toEqual(["api", "zeta"]);
    const api = tree.folders[0];
    expect(api?.name).toBe("api");
    expect(api?.docs.map((d) => d.id)).toEqual([4]);
    expect(api?.folders.map((f) => [f.name, f.path])).toEqual([
      ["auth", "api/auth"],
      ["v2", "api/v2"],
    ]);
    expect(folderPaths(tree)).toEqual(["api", "api/auth", "api/v2", "zeta"]);
  });

  it("creates intermediate folders that hold no documents themselves", () => {
    const tree = buildFolderTree([doc(1, "a/b/c")]);
    expect(folderPaths(tree)).toEqual(["a", "a/b", "a/b/c"]);
    expect(tree.folders[0]?.docs).toEqual([]);
  });

  it("returns an empty root for no documents", () => {
    expect(buildFolderTree([])).toEqual({ name: "", path: "", folders: [], docs: [] });
  });
});

describe("folderAncestors", () => {
  it.each([
    ["", []],
    ["a", ["a"]],
    ["a/b/c", ["a", "a/b", "a/b/c"]],
  ])("%j -> %j", (input, want) => {
    expect(folderAncestors(input)).toEqual(want);
  });
});

describe("parseFolderPaths", () => {
  it.each([
    [undefined, []],
    ["a", []],
    [
      ["a", "a/b", 3, "", null, "a"],
      ["a", "a/b"],
    ],
  ])("%j -> %j", (input, want) => {
    expect([...parseFolderPaths(input)]).toEqual(want);
  });
});
