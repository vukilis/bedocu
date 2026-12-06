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
