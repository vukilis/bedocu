import { describe, expect, it } from "vitest";
import { parseExpanded } from "./expanded";
import { isToggleShortcut } from "./sidebar-context";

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

describe("isToggleShortcut", () => {
  const key = (
    k: string,
    mods: Partial<Record<"ctrlKey" | "metaKey" | "altKey" | "shiftKey", boolean>> = {},
  ) => ({
    key: k,
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    ...mods,
  });
  it.each([
    [key("b", { ctrlKey: true }), true],
    [key("B", { metaKey: true }), true],
    [key("b"), false],
    [key("b", { ctrlKey: true, shiftKey: true }), false],
    [key("b", { ctrlKey: true, altKey: true }), false],
    [key("n", { ctrlKey: true }), false],
  ])("%j -> %s", (e, want) => {
    expect(isToggleShortcut(e)).toBe(want);
  });
});
