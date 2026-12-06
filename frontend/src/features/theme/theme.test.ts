import { describe, expect, it } from "vitest";
import { isTheme, resolveTheme } from "./theme";

describe("resolveTheme", () => {
  it.each([
    ["light", false, "light"],
    ["light", true, "light"],
    ["dark", false, "dark"],
    ["system", false, "light"],
    ["system", true, "dark"],
  ] as const)("%s (system dark: %s) -> %s", (theme, systemDark, want) => {
    expect(resolveTheme(theme, systemDark)).toBe(want);
  });
});

describe("isTheme", () => {
  it.each([
    ["light", true],
    ["system", true],
    ["Dark", false],
    [null, false],
    [undefined, false],
  ])("%s -> %s", (v, want) => {
    expect(isTheme(v)).toBe(want);
  });
});
