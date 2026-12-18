import { describe, expect, it } from "vitest";
import type { Collection, DocumentSummary } from "@/lib/api/types";
import {
  buildFolderTree,
  buildProjectTree,
  filterTreeByType,
  folderAncestors,
  folderPaths,
  nodeEditors,
  treeAncestors,
  treeKey,
  treeKeys,
} from "./folder-tree";

// dir = [<collection-slug>/][<folder>]; the collection id is derived from the
// first segment, so every dir that starts with "api" is collection 10.
const collectionIds: Record<string, number> = { api: 10, zeta: 20, a: 30 };
const doc = (id: number, dir: string, title = `doc ${id}`): DocumentSummary => ({
  id,
  type: "documentation",
  project_id: 1,
  collection_id: dir ? (collectionIds[dir.split("/")[0] ?? ""] ?? null) : null,
  folder: dir.split("/").slice(1).join("/"),
  dir,
  title,
  slug: `doc-${id}`,
  version: 1,
  updated_at: 0,
  updated_by: null,
  can_write: true,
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

  it("marks collections and folders inside them", () => {
    const tree = buildFolderTree([doc(1, "api/v2/deep"), doc(2, "zeta")]);
    const api = tree.folders[0];
    expect([api?.collectionId, api?.folder]).toEqual([10, ""]);
    const v2 = api?.folders[0];
    expect([v2?.path, v2?.collectionId, v2?.folder]).toEqual(["api/v2", 10, "v2"]);
    const deep = v2?.folders[0];
    expect([deep?.path, deep?.collectionId, deep?.folder]).toEqual(["api/v2/deep", 10, "v2/deep"]);
    expect([tree.folders[1]?.collectionId, tree.folders[1]?.folder]).toEqual([20, ""]);
  });

  it("creates intermediate folders that hold no documents themselves", () => {
    const tree = buildFolderTree([doc(1, "a/b/c")]);
    expect(folderPaths(tree)).toEqual(["a", "a/b", "a/b/c"]);
    expect(tree.folders[0]?.docs).toEqual([]);
  });

  it("returns an empty root for no documents", () => {
    expect(buildFolderTree([])).toEqual({
      name: "",
      path: "",
      collectionId: null,
      folder: "",
      folders: [],
      docs: [],
    });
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

const col = (
  id: number,
  name: string,
  position: number,
  slug = name.toLowerCase(),
): Collection => ({
  id,
  project_id: 1,
  name,
  slug,
  icon: "",
  color: "",
  can_read: true,
  can_write: true,
  can_manage: false,
  position,
  created_at: 0,
  updated_at: 0,
});

describe("buildProjectTree", () => {
  it("puts root notes first and lists collections by position, then name, empty ones too", () => {
    const tree = buildProjectTree(
      [doc(1, "", "A"), doc(2, "api"), doc(3, "", "B")],
      [col(20, "Zeta", 0, "zeta"), col(10, "API", 1, "api"), col(40, "Empty", 0, "empty")],
    );
    expect(tree.docs.map((d) => d.id)).toEqual([1, 3]);
    expect(tree.collections.map((c) => [c.name, c.key])).toEqual([
      ["Empty", "c:40"],
      ["Zeta", "c:20"],
      ["API", "c:10"],
    ]);
    expect(tree.collections[2]?.docs.map((d) => d.id)).toEqual([2]);
    expect(tree.collections[0]?.collection?.slug).toBe("empty");
  });

  it("nests folders inside collections, sorted by name, with id-based keys", () => {
    const tree = buildProjectTree(
      [doc(1, "api/v2/deep"), doc(2, "api/auth"), doc(3, "api/v2")],
      [col(10, "API", 0)],
    );
    const api = tree.collections[0];
    expect(api?.folders.map((f) => [f.name, f.folder, f.key])).toEqual([
      ["auth", "auth", "c:10/auth"],
      ["v2", "v2", "c:10/v2"],
    ]);
    const v2 = api?.folders[1];
    expect(v2?.docs.map((d) => d.id)).toEqual([3]);
    expect(v2?.folders[0]?.key).toBe("c:10/v2/deep");
    expect(treeKeys(tree)).toEqual(["c:10", "c:10/auth", "c:10/v2", "c:10/v2/deep"]);
  });

  it("names a collection missing from the list by its slug and puts it last", () => {
    const tree = buildProjectTree([doc(1, "zeta/x"), doc(2, "a")], [col(10, "API", 5)]);
    expect(tree.collections.map((c) => [c.name, c.collectionId, c.collection === null])).toEqual([
      ["API", 10, false],
      ["a", 30, true],
      ["zeta", 20, true],
    ]);
    expect(tree.collections[2]?.folders[0]?.key).toBe("c:20/x");
  });

  it("is empty for no notes and no collections", () => {
    expect(buildProjectTree([])).toEqual({ docs: [], collections: [] });
  });
});

describe("treeKey / treeAncestors", () => {
  it("keys collections and folders apart", () => {
    expect(treeKey(5)).toBe("c:5");
    expect(treeKey(5, "api/v2")).toBe("c:5/api/v2");
  });
  it.each([
    [null, "", []],
    [5, "", ["c:5"]],
    [5, "a/b", ["c:5", "c:5/a", "c:5/a/b"]],
  ] as const)("(%j, %j) -> %j", (id, folder, want) => {
    expect(treeAncestors(id, folder)).toEqual(want);
  });
});

describe("nodeEditors", () => {
  it("collects the editors of notes in a folder and below", () => {
    const alice = { id: 7, username: "alice" };
    const bob = { id: 8, username: "bob" };
    const docs = [
      { ...doc(1, "api/v2"), editing: alice },
      { ...doc(2, "api/v2/deep"), editing: bob },
      { ...doc(3, "api/other"), editing: bob },
      doc(4, "api/v2"),
    ];
    const tree = buildProjectTree(docs);
    const v2 = tree.collections[0]?.folders.find((f) => f.name === "v2");
    expect(v2 && nodeEditors(v2)).toEqual([alice, bob]);
  });
});

describe("filterTreeByType", () => {
  const typed = (id: number, dir: string, type: DocumentSummary["type"]) => ({
    ...doc(id, dir),
    type,
  });
  const tree = buildProjectTree([
    typed(1, "", "documentation"),
    typed(2, "", "install"),
    typed(3, "api", "documentation"),
    typed(4, "api/v2", "install"),
    typed(5, "api/v2/deep", "documentation"),
    typed(6, "api/v1", "documentation"),
    typed(7, "zeta/x", "diagram"),
  ]);
  const ids = (docs: DocumentSummary[]) => docs.map((d) => d.id);

  it("returns the tree itself without a filter", () => {
    expect(filterTreeByType(tree, null)).toBe(tree);
  });

  it("keeps matching notes and folders that hold one, and every collection", () => {
    const t = filterTreeByType(tree, "install");
    expect(ids(t.docs)).toEqual([2]);
    expect(t.collections.map((c) => c.name)).toEqual(["api", "zeta"]);
    const [api, zeta] = t.collections;
    expect(ids(api?.docs ?? [])).toEqual([]);
    expect(api?.folders.map((f) => f.folder)).toEqual(["v2"]);
    expect(ids(api?.folders[0]?.docs ?? [])).toEqual([4]);
    expect(api?.folders[0]?.folders).toEqual([]);
    expect(zeta?.folders).toEqual([]);
  });

  it("keeps parents of a deep match", () => {
    const t = filterTreeByType(tree, "diagram");
    expect(t.collections[1]?.folders.map((f) => f.folder)).toEqual(["x"]);
    const docs = filterTreeByType(tree, "documentation");
    const v2 = docs.collections[0]?.folders.find((f) => f.folder === "v2");
    expect(ids(v2?.docs ?? [])).toEqual([]);
    expect(v2?.folders.map((f) => f.folder)).toEqual(["v2/deep"]);
  });

  it("does not touch the input", () => {
    filterTreeByType(tree, "diagram");
    expect(ids(tree.docs)).toEqual([1, 2]);
  });
});
