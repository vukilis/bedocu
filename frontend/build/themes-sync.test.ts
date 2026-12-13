import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { DEFAULT_SYNTAX_THEME, SYNTAX_THEMES } from "../src/features/editor/highlight";

// The backend validates syntax_theme against config.SyntaxThemes; it must
// list exactly the themes this bundle ships.
describe("syntax themes", () => {
  it("match config.SyntaxThemes in the Go backend", () => {
    const src = readFileSync(
      fileURLToPath(new URL("../../backend/internal/config/config.go", import.meta.url)),
      "utf8",
    );
    const block = /SyntaxThemes = \[\]string\{([^}]*)\}/.exec(src)?.[1];
    expect(block, "SyntaxThemes not found in config.go").toBeDefined();
    const goThemes = [...(block ?? "").matchAll(/"([^"]+)"/g)].map((m) => m[1]);
    expect([...goThemes].sort()).toEqual([...SYNTAX_THEMES].sort());
    expect(goThemes).toContain(DEFAULT_SYNTAX_THEME);
  });
});

// Every palette must exist in index.css (light + dark), public/theme-init.js
// and config.ColorThemes in the Go backend.
describe("colour themes stay in sync", () => {
  // Parsed from the sources: the build tsconfig has no "@/" alias or DOM types.
  const read = (rel: string) => readFileSync(fileURLToPath(new URL(rel, import.meta.url)), "utf8");
  const strings = (s: string) => [...s.matchAll(/"([^"]+)"/g)].map((m) => m[1]);
  const all = [...read("../src/features/theme/palettes.ts").matchAll(/value: "([^"]+)"/g)].map(
    (m) => m[1],
  );
  const palettes = all.filter((v) => v !== "neutral");
  const appearance = read("../src/features/theme/appearance.ts");
  const varList = (name: string) =>
    strings(new RegExp(`${name} = \\[([^\\]]*)\\]`).exec(appearance)?.[1] ?? "");

  it("index.css defines each palette", () => {
    const css = read("../src/index.css");
    for (const p of palettes) expect(css, p).toContain(`[data-palette="${p}"]`);
  });

  it("theme-init.js knows each palette and the cache key", () => {
    const js = read("../public/theme-init.js");
    const list = /const palettes = \[([^\]]*)\]/.exec(js)?.[1] ?? "";
    expect(strings(list).sort()).toEqual([...palettes].sort());
    const key = /APPEARANCE_KEY = "([^"]+)"/.exec(appearance)?.[1];
    expect(js).toContain(`"bedocu:${key}"`);
    const vars = [...varList("ACCENT_VARS"), ...varList("ACCENT_TEXT_VARS")];
    expect(vars).toHaveLength(5);
    for (const v of vars) expect(js).toContain(`"${v}"`);
  });

  it("matches config.ColorThemes in the Go backend", () => {
    const go = read("../../backend/internal/config/config.go");
    const block = /ColorThemes = \[\]string\{([^}]*)\}/.exec(go)?.[1];
    expect(block, "ColorThemes not found in config.go").toBeDefined();
    expect(strings(block ?? "").sort()).toEqual([...all].sort());
  });
});
