import { describe, expect, it } from "vitest";
import {
  folderMoveProblem,
  isWithinFolder,
  joinFolder,
  lastSegment,
  movedFolderPath,
  parentFolder,
} from "./folder-move";

describe("folder paths", () => {
  it.each([
    ["a", "", "a"],
    ["a/b", "a", "b"],
    ["a/b/c", "a/b", "c"],
  ])("%s → parent %s, last %s", (f, parent, last) => {
    expect(parentFolder(f)).toBe(parent);
    expect(lastSegment(f)).toBe(last);
  });

  it("joins and trims segments", () => {
    expect(joinFolder("", "x")).toBe("x");
    expect(joinFolder("a/b", " x / y ")).toBe("a/b/x/y");
    expect(joinFolder("a", "")).toBe("a");
    expect(joinFolder("", "/")).toBe("");
  });

  it("computes the moved path", () => {
    expect(movedFolderPath("api/v2", "")).toBe("v2");
    expect(movedFolderPath("v2", "guides/api")).toBe("guides/api/v2");
  });

  it("tells sub-folders apart from siblings with a common prefix", () => {
    expect(isWithinFolder("api", "api")).toBe(true);
    expect(isWithinFolder("api/v2", "api")).toBe(true);
    expect(isWithinFolder("apis", "api")).toBe(false);
  });
});

describe("folderMoveProblem", () => {
  const src = { collectionId: 1, folder: "api/v2" };
  it.each([
    ["itself", { collectionId: 1, folder: "api/v2" }, "self"],
    ["its sub-folder", { collectionId: 1, folder: "api/v2/x" }, "self"],
    ["its parent", { collectionId: 1, folder: "api" }, "unchanged"],
    ["collection root", { collectionId: 1, folder: "" }, null],
    ["a sibling with a common prefix", { collectionId: 1, folder: "api/v2x" }, null],
    ["another collection, same path", { collectionId: 2, folder: "api/v2" }, null],
    ["parent typed loosely", { collectionId: 1, folder: " api/ " }, "unchanged"],
  ] as const)("%s", (_name, parent, want) => {
    expect(folderMoveProblem(src, parent)).toBe(want);
  });
});
