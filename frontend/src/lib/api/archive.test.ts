import { describe, expect, it } from "vitest";
import { listQuery } from "./archive";

describe("listQuery", () => {
  it.each([
    [0, null, "limit=50"],
    [3, null, "limit=50&category_id=3"],
    [0, "abc", "limit=50&cursor=abc"],
    [7, "a+b/c", "limit=50&category_id=7&cursor=a%2Bb%2Fc"],
  ])("category %i, cursor %s → %s", (cat, cursor, want) => {
    expect(listQuery(cat, cursor)).toBe(want);
  });
});
