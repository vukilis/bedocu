import { describe, expect, it } from "vitest";
import { loadThemeData, SYNTAX_THEMES } from "./highlight";
import { monacoThemeFromShiki, normalizeHex } from "./monaco-theme";

// Monaco's token color check (editor/common/languages/supports/tokenization.js).
const MONACO_TOKEN_COLOR = /^#?([0-9A-Fa-f]{6})([0-9A-Fa-f]{2})?$/;

describe("normalizeHex", () => {
  it.each([
    ["#fff", "#ffffff"],
    ["#FfF", "#ffffff"],
    ["#0f08", "#00ff0088"],
    ["#24292e", "#24292e"],
    ["#AE81FFA0", "#ae81ffa0"],
    ["inherit", undefined],
    ["#ff", undefined],
    [undefined, undefined],
  ])("%j", (input, want) => {
    expect(normalizeHex(input)).toBe(want);
  });
});

describe("monacoThemeFromShiki", () => {
  it.each(SYNTAX_THEMES)("%s gives Monaco-valid colors", async (name) => {
    const t = monacoThemeFromShiki(await loadThemeData(name));
    // Monaco turns editor.foreground/background into the default token colors.
    for (const k of ["editor.foreground", "editor.background"]) {
      const c = t.colors[k];
      if (c) expect(c, k).toMatch(MONACO_TOKEN_COLOR);
    }
    for (const r of t.rules) {
      if (r.foreground) expect(r.foreground, r.token).toMatch(MONACO_TOKEN_COLOR);
    }
  });
});
