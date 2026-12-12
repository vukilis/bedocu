// Lazy shiki highlighter for the preview. Only a curated set of grammars and
// themes is bundled, each as its own chunk loaded on first use, and the
// JavaScript regex engine is used instead of the Oniguruma WASM blob.
import type { HighlighterCore, LanguageRegistration, ThemeRegistrationRaw } from "shiki/core";

type Loader<T> = () => Promise<{ default: T }>;

const LANGS: Record<string, Loader<LanguageRegistration[]>> = {
  bash: () => import("shiki/langs/bash.mjs"),
  c: () => import("shiki/langs/c.mjs"),
  cpp: () => import("shiki/langs/cpp.mjs"),
  csharp: () => import("shiki/langs/csharp.mjs"),
  css: () => import("shiki/langs/css.mjs"),
  diff: () => import("shiki/langs/diff.mjs"),
  dockerfile: () => import("shiki/langs/dockerfile.mjs"),
  go: () => import("shiki/langs/go.mjs"),
  graphql: () => import("shiki/langs/graphql.mjs"),
  hcl: () => import("shiki/langs/hcl.mjs"),
  html: () => import("shiki/langs/html.mjs"),
  ini: () => import("shiki/langs/ini.mjs"),
  java: () => import("shiki/langs/java.mjs"),
  javascript: () => import("shiki/langs/javascript.mjs"),
  json: () => import("shiki/langs/json.mjs"),
  jsonc: () => import("shiki/langs/jsonc.mjs"),
  jsx: () => import("shiki/langs/jsx.mjs"),
  kotlin: () => import("shiki/langs/kotlin.mjs"),
  lua: () => import("shiki/langs/lua.mjs"),
  makefile: () => import("shiki/langs/makefile.mjs"),
  markdown: () => import("shiki/langs/markdown.mjs"),
  nginx: () => import("shiki/langs/nginx.mjs"),
  nix: () => import("shiki/langs/nix.mjs"),
  php: () => import("shiki/langs/php.mjs"),
  powershell: () => import("shiki/langs/powershell.mjs"),
  proto: () => import("shiki/langs/proto.mjs"),
  python: () => import("shiki/langs/python.mjs"),
  ruby: () => import("shiki/langs/ruby.mjs"),
  rust: () => import("shiki/langs/rust.mjs"),
  scss: () => import("shiki/langs/scss.mjs"),
  sql: () => import("shiki/langs/sql.mjs"),
  swift: () => import("shiki/langs/swift.mjs"),
  toml: () => import("shiki/langs/toml.mjs"),
  tsx: () => import("shiki/langs/tsx.mjs"),
  typescript: () => import("shiki/langs/typescript.mjs"),
  xml: () => import("shiki/langs/xml.mjs"),
  yaml: () => import("shiki/langs/yaml.mjs"),
};

const ALIASES: Record<string, string> = {
  sh: "bash",
  shell: "bash",
  shellscript: "bash",
  zsh: "bash",
  console: "bash",
  terminal: "bash",
  "c++": "cpp",
  "c#": "csharp",
  cs: "csharp",
  docker: "dockerfile",
  golang: "go",
  gql: "graphql",
  terraform: "hcl",
  tf: "hcl",
  htm: "html",
  conf: "ini",
  js: "javascript",
  mjs: "javascript",
  cjs: "javascript",
  kt: "kotlin",
  make: "makefile",
  md: "markdown",
  ps1: "powershell",
  pwsh: "powershell",
  protobuf: "proto",
  py: "python",
  rb: "ruby",
  rs: "rust",
  ts: "typescript",
  mts: "typescript",
  svg: "xml",
  yml: "yaml",
};

const THEMES: Record<string, Loader<ThemeRegistrationRaw>> = {
  "catppuccin-latte": () => import("shiki/themes/catppuccin-latte.mjs"),
  "catppuccin-mocha": () => import("shiki/themes/catppuccin-mocha.mjs"),
  "dark-plus": () => import("shiki/themes/dark-plus.mjs"),
  dracula: () => import("shiki/themes/dracula.mjs"),
  "github-dark": () => import("shiki/themes/github-dark.mjs"),
  "github-light": () => import("shiki/themes/github-light.mjs"),
  "light-plus": () => import("shiki/themes/light-plus.mjs"),
  "min-dark": () => import("shiki/themes/min-dark.mjs"),
  "min-light": () => import("shiki/themes/min-light.mjs"),
  monokai: () => import("shiki/themes/monokai.mjs"),
  nord: () => import("shiki/themes/nord.mjs"),
  "one-dark-pro": () => import("shiki/themes/one-dark-pro.mjs"),
  "one-light": () => import("shiki/themes/one-light.mjs"),
  "rose-pine": () => import("shiki/themes/rose-pine.mjs"),
  "rose-pine-dawn": () => import("shiki/themes/rose-pine-dawn.mjs"),
  "solarized-dark": () => import("shiki/themes/solarized-dark.mjs"),
  "solarized-light": () => import("shiki/themes/solarized-light.mjs"),
  "tokyo-night": () => import("shiki/themes/tokyo-night.mjs"),
  "vitesse-dark": () => import("shiki/themes/vitesse-dark.mjs"),
  "vitesse-light": () => import("shiki/themes/vitesse-light.mjs"),
};

/** Syntax themes the editor and preview support (preference values). */
export const SYNTAX_THEMES = Object.keys(THEMES);
export const DEFAULT_SYNTAX_THEME = "github-dark";

/** The bundled theme for a preference value (unknown names fall back to the default). */
export function resolveTheme(name: string): string {
  return name in THEMES ? name : DEFAULT_SYNTAX_THEME;
}

/** The bundled grammar for a fence info string ("TS", "js {1,3}"), or null. */
export function resolveLang(info: string): string | null {
  const name = info.trim().split(/[\s{]/, 1)[0]?.toLowerCase() ?? "";
  const lang = ALIASES[name] ?? name;
  return lang in LANGS ? lang : null;
}

let core: Promise<HighlighterCore> | null = null;
const themeData = new Map<string, Promise<ThemeRegistrationRaw>>();

function highlighter(): Promise<HighlighterCore> {
  core ??= Promise.all([import("shiki/core"), import("shiki/engine/javascript")]).then(
    ([{ createHighlighterCore }, { createJavaScriptRegexEngine }]) =>
      createHighlighterCore({ engine: createJavaScriptRegexEngine({ forgiving: true }) }),
  );
  return core;
}

/** The raw theme (for building the matching Monaco theme). */
export function loadThemeData(name: string): Promise<ThemeRegistrationRaw> {
  const key = resolveTheme(name);
  let p = themeData.get(key);
  if (!p) {
    const load = THEMES[key] ?? THEMES[DEFAULT_SYNTAX_THEME];
    if (!load) throw new Error("no syntax themes bundled");
    p = load().then((m) => m.default);
    themeData.set(key, p);
  }
  return p;
}

/**
 * Returns a highlighter with the theme and the given grammars loaded
 * (missing ones are fetched first). Grammar names must come from resolveLang.
 */
export async function getHighlighter(theme: string, langs: string[]): Promise<HighlighterCore> {
  const h = await highlighter();
  const t = resolveTheme(theme);
  const jobs: Promise<unknown>[] = [];
  if (!h.getLoadedThemes().includes(t)) {
    jobs.push(loadThemeData(t).then((data) => h.loadTheme(data)));
  }
  const loaded = new Set(h.getLoadedLanguages());
  for (const l of langs) {
    const load = LANGS[l];
    if (load && !loaded.has(l)) jobs.push(load().then((m) => h.loadLanguage(...m.default)));
  }
  await Promise.all(jobs);
  return h;
}
