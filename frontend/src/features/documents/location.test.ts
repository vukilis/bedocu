import { describe, expect, it } from "vitest";
import {
  canWriteAt,
  folderSuggestions,
  normalizeFolder,
  type PickedLocation,
  sameLocation,
  withCollection,
  withFolder,
  withProject,
} from "./location";

const loc: PickedLocation = { project_id: 1, collection_id: 2, folder: "api/v2" };

describe("location reset rules", () => {
  it("another project starts at its root", () => {
    expect(withProject(loc, 3)).toEqual({ project_id: 3, collection_id: null, folder: "" });
  });
  it("the same project keeps the place", () => {
    expect(withProject(loc, 1)).toBe(loc);
  });
  it("another collection starts at its root", () => {
    expect(withCollection(loc, 4)).toEqual({ project_id: 1, collection_id: 4, folder: "" });
    expect(withCollection(loc, null)).toEqual({ project_id: 1, collection_id: null, folder: "" });
  });
  it("the same collection keeps the folder", () => {
    expect(withCollection(loc, 2)).toBe(loc);
  });
  it("a folder needs a collection", () => {
    expect(withFolder(loc, "x")).toEqual({ ...loc, folder: "x" });
    const root: PickedLocation = { project_id: 1, collection_id: null, folder: "" };
    expect(withFolder(root, "x")).toBe(root);
  });
});

describe("normalizeFolder / sameLocation", () => {
  it.each([
    ["", ""],
    ["/", ""],
    ["/api/ v2/", "api/v2"],
    ["a//b", "a/b"],
  ])("%j → %j", (input, want) => {
    expect(normalizeFolder(input)).toBe(want);
  });
  it("compares loosely by folder", () => {
    expect(sameLocation(loc, { ...loc, folder: "/api/v2/" })).toBe(true);
    expect(sameLocation(loc, { ...loc, collection_id: null })).toBe(false);
    expect(sameLocation(loc, { ...loc, project_id: 9 })).toBe(false);
  });
});

describe("folderSuggestions", () => {
  const docs = [
    { collection_id: 2, folder: "api/v2" },
    { collection_id: 2, folder: "guide" },
    { collection_id: 2, folder: "" },
    { collection_id: 5, folder: "other" },
    { collection_id: null, folder: "" },
  ];
  it("lists one collection's folders and their parents", () => {
    expect(folderSuggestions(docs, 2)).toEqual(["api", "api/v2", "guide"]);
    expect(folderSuggestions(docs, 5)).toEqual(["other"]);
  });
  it("has none at the project root or before the documents load", () => {
    expect(folderSuggestions(docs, null)).toEqual([]);
    expect(folderSuggestions(undefined, 2)).toEqual([]);
  });
});

describe("canWriteAt", () => {
  const cols = [
    { id: 1, can_write: false },
    { id: 2, can_write: true },
  ];
  it.each([
    ["root of a writable project", { can_write: true }, null, true],
    ["root of a read-only project", { can_write: false }, null, false],
    ["narrowed collection", { can_write: true }, 1, false],
    ["widened collection", { can_write: false }, 2, true],
    ["unknown collection follows the project", { can_write: true }, 9, true],
    ["no project", undefined, null, false],
  ] as const)("%s", (_, project, collectionId, want) => {
    expect(canWriteAt(project, cols, collectionId)).toBe(want);
  });
});
