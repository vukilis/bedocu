import { describe, expect, it } from "vitest";
import { formatRatio, normalizeHex } from "./accent-form";

describe("normalizeHex", () => {
  it.each([
    ["#1D4ED8", "#1d4ed8"],
    ["1d4ed8", "#1d4ed8"],
    ["  #ffffff ", "#ffffff"],
    ["", ""],
    ["   ", ""],
    ["#fff", null],
    ["#12345g", null],
    ["##123456", null],
    ["red", null],
  ])("%j -> %j", (input, want) => {
    expect(normalizeHex(input)).toBe(want);
  });
});

describe("formatRatio", () => {
  it.each([
    [4.49, "4.4:1"],
    [4.5, "4.5:1"],
    [21, "21.0:1"],
    [1, "1.0:1"],
  ])("%d -> %s", (r, want) => {
    expect(formatRatio(r)).toBe(want);
  });
});
