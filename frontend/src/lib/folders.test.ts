import { describe, expect, it } from "vitest";
import { parentFolder, renameFolderPath } from "./folders";

describe("renameFolderPath", () => {
  it.each([
    ["api/v2", "api/v2", "api/v3", "api/v3"],
    ["api/v2/internal", "api/v2", "api/v3", "api/v3/internal"],
    ["api", "api/v2", "api/v3", "api"],
    ["api/v20", "api/v2", "api/v3", "api/v20"],
    ["api-old/x", "api", "ref", "api-old/x"],
    ["api/x", "api", "ref", "ref/x"],
    ["", "api", "ref", ""],
    ["api/x", "", "ref", "api/x"],
  ])("%s with %s → %s", (path, from, to, want) => {
    expect(renameFolderPath(path, from, to)).toBe(want);
  });
});

describe("parentFolder", () => {
  it.each([
    ["a/b/c", "a/b"],
    ["a", ""],
    ["", ""],
  ])("%s → %s", (path, want) => {
    expect(parentFolder(path)).toBe(want);
  });
});
