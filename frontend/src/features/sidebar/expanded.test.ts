import { describe, expect, it } from "vitest";
import { renameFolderPath } from "@/lib/folders";
import { parseExpanded, parseTreeKeys } from "./expanded";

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
