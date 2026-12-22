import { describe, expect, it } from "vitest";
import { renameFolderPath } from "@/lib/folders";
import { parseExpanded, parseTreeKeys, splitMovedKeys } from "./expanded";

describe("parseExpanded", () => {
  it.each([
    [undefined, []],
    ["1,2", []],
    [{ 1: true }, []],
    [
      [1, 2, 2],
      [1, 2],
    ],
    [[3, "4", -1, 0, 1.5, null], [3]],
  ])("%j -> %j", (input, want) => {
    expect([...parseExpanded(input)]).toEqual(want);
  });
});

describe("parseTreeKeys", () => {
  it.each([
    [undefined, []],
    ["c:1", []],
    [
      [
        "c:1",
        "c:1/api/v2",
        "c:1",
        "c:0",
        "c:01",
        "c:x",
        "api",
        "api/v2",
        "",
        3,
        null,
        "c:2/",
        "c:2//a",
      ],
      ["c:1", "c:1/api/v2"],
    ],
  ])("%j -> %j", (input, want) => {
    expect([...parseTreeKeys(input)]).toEqual(want);
  });
});

describe("folder rename on tree keys", () => {
  it.each([
    ["c:1/api", "c:1/api", "c:1/rest", "c:1/rest"],
    ["c:1/api/v2", "c:1/api", "c:1/rest", "c:1/rest/v2"],
    ["c:1", "c:1/api", "c:1/rest", "c:1"],
    ["c:1/apis", "c:1/api", "c:1/rest", "c:1/apis"],
    ["c:12/api", "c:1/api", "c:1/rest", "c:12/api"],
  ])("%j (%j → %j) -> %j", (key, from, to, want) => {
    expect(renameFolderPath(key, from, to)).toBe(want);
  });
});

describe("splitMovedKeys", () => {
  it("re-roots the folder and its sub-folders, keeps the rest", () => {
    const keys = ["c:1", "c:1/a", "c:1/a/b", "c:1/ab", "c:2/x"];
    expect(splitMovedKeys(keys, "c:1/a", "c:3/p/a")).toEqual({
      kept: ["c:1", "c:1/ab", "c:2/x"],
      moved: ["c:3/p/a", "c:3/p/a/b"],
    });
  });
  it("moves nothing when the folder was collapsed", () => {
    expect(splitMovedKeys(["c:1"], "c:1/a", "c:2/a").moved).toEqual([]);
  });
});
