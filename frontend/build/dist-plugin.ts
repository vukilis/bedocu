// Build-time helpers for the embedded dist directory (no extra dependencies):
//  - precompress text assets to .br and .gz so the Go server can serve them
//    by Accept-Encoding without compressing at request time;
//  - recreate dist/.gitkeep, which `emptyOutDir` deletes but go:embed needs;
//  - enforce the initial-JS budget (budget.ts): the build fails above it.
import { readdir, readFile, stat, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";
import { brotliCompress, constants, gzip } from "node:zlib";
import type { Plugin } from "vite";
import { checkBudget, INITIAL_JS_BUDGET, kb } from "./budget.ts";

const brotli = promisify(brotliCompress);
const gz = promisify(gzip);

const COMPRESSIBLE = /\.(?:js|mjs|css|html|svg|json|txt|xml|wasm|webmanifest|ico|ttf|otf|map)$/;
const MIN_SIZE = 1024;

async function* walk(dir: string): AsyncGenerator<string> {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const p = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(p);
    else if (entry.isFile()) yield p;
  }
}

async function precompress(file: string): Promise<void> {
  const data = await readFile(file);
  const [br, gzipped] = await Promise.all([
    brotli(data, {
      params: {
        [constants.BROTLI_PARAM_QUALITY]: constants.BROTLI_MAX_QUALITY,
        [constants.BROTLI_PARAM_SIZE_HINT]: data.length,
      },
    }),
    gz(data, { level: constants.Z_BEST_COMPRESSION }),
  ]);
  // Only keep a variant if it actually saves bytes.
  await Promise.all([
    br.length < data.length ? writeFile(`${file}.br`, br) : undefined,
    gzipped.length < data.length ? writeFile(`${file}.gz`, gzipped) : undefined,
  ]);
}

export function distPlugin(): Plugin {
  let outDir = "";
  return {
    name: "bedocu:dist",
    apply: "build",
    configResolved(config) {
      outDir = config.build.outDir;
    },
    async closeBundle() {
      const jobs: Promise<void>[] = [];
      for await (const file of walk(outDir)) {
        if (COMPRESSIBLE.test(file) && (await stat(file)).size >= MIN_SIZE) {
          jobs.push(precompress(file));
        }
      }
      await Promise.all(jobs);
      await writeFile(join(outDir, ".gitkeep"), "");

      const report = await checkBudget(outDir);
      const top = report.chunks.slice(0, 5).map((c) => `${c.file} ${kb(c.gzip)}`);
      this.info(
        `initial JS ${kb(report.total)} gzipped of ${kb(INITIAL_JS_BUDGET)} budget (${top.join(", ")})`,
      );
      if (report.errors.length > 0) {
        this.error(`bundle budget exceeded:\n  ${report.errors.join("\n  ")}`);
      }
    },
  };
}
