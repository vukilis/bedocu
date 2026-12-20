import { describe, expect, it } from "vitest";
import { parseTagsSearch } from "./search";

describe("parseTagsSearch", () => {
  it.each([
    [{}, {}],
    [{ tag: "linux/arch" }, { tag: "linux/arch" }],
    [{ tag: "#Linux" }, { tag: "linux" }],
    [{ tag: "bad tag" }, {}],
    [{ tag: 5 }, {}],
    [
      { tag: "go", project: "3", type: "todo" },
      { tag: "go", project: 3, type: "todo" },
    ],
    [{ project: "0", type: "nope" }, {}],
    [{ project: "1.5" }, {}],
  ])("%j → %j", (input, want) => {
    expect(parseTagsSearch(input)).toEqual(want);
  });
});
