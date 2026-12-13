import { mkdir, mkdtemp, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { checkBudget, htmlEntries, staticImports } from "./budget";

describe("htmlEntries", () => {
  it("finds module scripts and modulepreloads, not classic scripts", () => {
    const html = `<script src="/theme-init.js"></script>
<script type="module" crossorigin src="/assets/index-a.js"></script>
<link rel="modulepreload" crossorigin href="/assets/vendor-b.js">
<link rel="stylesheet" href="/assets/index.css">`;
    expect(htmlEntries(html).sort()).toEqual(["assets/index-a.js", "assets/vendor-b.js"]);
  });
});

describe("staticImports", () => {
  it("follows static imports and skips dynamic ones", () => {
    const code = `import{a as b,c}from"./dep-1.js";import"./side-2.js";const x=()=>import("./lazy-3.js");`;
    expect(staticImports(code).sort()).toEqual(["dep-1.js", "side-2.js"]);
  });
});

describe("checkBudget", () => {
  async function dist(files: Record<string, string>): Promise<string> {
    const dir = await mkdtemp(join(tmpdir(), "budget-"));
    await mkdir(join(dir, "assets"));
    for (const [name, body] of Object.entries(files)) await writeFile(join(dir, name), body);
    return dir;
  }

  it("sums the static graph and ignores lazy chunks", async () => {
    const dir = await dist({
      "index.html": `<script type="module" src="/assets/index-a.js"></script>`,
      "assets/index-a.js": `import"./dep-b.js";import("./monaco-c.js");`,
      "assets/dep-b.js": "export const b=1;",
      "assets/monaco-c.js": "x".repeat(100_000),
    });
    const r = await checkBudget(dir, 1024);
    expect(r.chunks.map((c) => c.file).sort()).toEqual(["assets/dep-b.js", "assets/index-a.js"]);
    expect(r.errors).toEqual([]);
  });

  it("fails when over budget or when Monaco is loaded up front", async () => {
    const dir = await dist({
      "index.html": `<script type="module" src="/assets/index-a.js"></script>`,
      "assets/index-a.js": `import"./monaco-c.js";`,
      "assets/monaco-c.js": crypto.getRandomValues(new Uint8Array(4096)).join(","),
    });
    const r = await checkBudget(dir, 1024);
    expect(r.errors).toHaveLength(2);
  });

  it("fails when the entry imports a shared chunk group", async () => {
    const dir = await dist({
      "index.html": `<script type="module" src="/assets/index-a.js"></script>`,
      "assets/index-a.js": `import{a as b}from"./icons-c.js";`,
      "assets/icons-c.js": `import{r}from"./index-a.js";`,
    });
    const r = await checkBudget(dir);
    expect(r.errors).toEqual([expect.stringContaining("icons-c.js")]);
  });
});
