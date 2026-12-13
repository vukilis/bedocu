// Bundle budget, checked at the end of every production build (see
// dist-plugin.ts). "Initial JS" is what the browser must fetch before the app
// can start: the entry scripts in index.html, their modulepreloads and every
// chunk they import statically. Lazy routes (dynamic import()) are not part
// of it. Sizes are gzip level 9, the same as the precompressed .gz files.
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { gzipSync } from "node:zlib";

/** Maximum gzipped size of the initial JS (without Monaco). */
export const INITIAL_JS_BUDGET = 150 * 1024;

/** Monaco's chunk name prefix (manualChunks/rolldown naming of the lazy chunk). */
const MONACO_CHUNK = /^monaco-[\w-]+\.js$/;

/**
 * The lazy routes' shared groups (chunks.ts). They import React and friends
 * from the entry, so the entry importing them back is a cycle: the group
 * runs first and finds React undefined (blank page). It happens when entry
 * code imports an icon or primitive through its barrel.
 */
const GROUP_CHUNK = /^(?:icons|ui)-[\w-]+\.js$/;

const ENTRY_SCRIPT = /<script\b[^>]*\btype="module"[^>]*\bsrc="\/([^"]+\.js)"/g;
const MODULE_PRELOAD = /<link\b[^>]*\brel="modulepreload"[^>]*\bhref="\/([^"]+\.js)"/g;
// Static ESM imports in minified output: `import{a as b}from"./x.js"` and
// `import"./x.js"`. Dynamic `import("./x.js")` is excluded by the `(` guard.
const STATIC_IMPORT = /\bimport\s*(?:[^"'();]*?\bfrom\s*)?["']\.\/([^"']+\.js)["']/g;

/** Entry scripts and modulepreloads referenced by index.html (paths relative to dist/). */
export function htmlEntries(html: string): string[] {
  const out = new Set<string>();
  for (const re of [ENTRY_SCRIPT, MODULE_PRELOAD]) {
    for (const m of html.matchAll(re)) if (m[1]) out.add(m[1]);
  }
  return [...out];
}

/** File names a chunk imports statically (siblings in the same directory). */
export function staticImports(code: string): string[] {
  const out = new Set<string>();
  for (const m of code.matchAll(STATIC_IMPORT)) if (m[1]) out.add(m[1]);
  return [...out];
}

export interface BudgetReport {
  /** Chunks in the initial graph with their gzipped sizes, largest first. */
  chunks: { file: string; gzip: number }[];
  total: number;
  errors: string[];
}

/** Walks the initial chunk graph of a built dist directory and checks the budget. */
export async function checkBudget(
  distDir: string,
  budget = INITIAL_JS_BUDGET,
): Promise<BudgetReport> {
  const html = await readFile(join(distDir, "index.html"), "utf8");
  const queue = htmlEntries(html);
  const seen = new Map<string, number>();
  const errors: string[] = [];
  if (queue.length === 0) errors.push("index.html references no module script");

  while (queue.length > 0) {
    const file = queue.pop() as string;
    if (seen.has(file)) continue;
    const code = await readFile(join(distDir, file));
    seen.set(file, gzipSync(code, { level: 9 }).length);
    const dir = file.slice(0, file.lastIndexOf("/") + 1);
    for (const dep of staticImports(code.toString("utf8"))) queue.push(dir + dep);
  }

  const chunks = [...seen].map(([file, gzip]) => ({ file, gzip })).sort((a, b) => b.gzip - a.gzip);
  const total = chunks.reduce((n, c) => n + c.gzip, 0);
  if (total > budget) {
    errors.push(`initial JS is ${kb(total)} gzipped, budget ${kb(budget)}`);
  }
  for (const c of chunks) {
    const name = c.file.slice(c.file.lastIndexOf("/") + 1);
    if (MONACO_CHUNK.test(name)) errors.push(`Monaco chunk ${c.file} is part of the initial JS`);
    if (GROUP_CHUNK.test(name))
      errors.push(
        `Chunk group ${c.file} is part of the initial JS: import icons and primitives by subpath in entry code`,
      );
  }
  return { chunks, total, errors };
}

export function kb(bytes: number): string {
  return `${(bytes / 1024).toFixed(1)} KB`;
}
