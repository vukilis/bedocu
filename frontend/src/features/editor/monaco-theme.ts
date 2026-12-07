// Builds a Monaco theme from a shiki (TextMate/VS Code) theme, so the editor
// and the preview's code blocks share one syntax theme preference.
import type { editor } from "monaco-editor/editor/editor.api";
import type { ThemeRegistrationRaw } from "shiki/core";

// Monaco's Markdown tokens → the TextMate scopes that color them in the theme.
const TOKEN_SCOPES: Record<string, string[]> = {
  keyword: ["markup.heading", "entity.name.section", "keyword"],
  "keyword.table": ["markup.heading", "keyword"],
  strong: ["markup.bold"],
  emphasis: ["markup.italic"],
  comment: ["markup.quote", "comment"],
  "comment.content": ["comment"],
  string: ["markup.fenced_code", "markup.raw", "markup.inline.raw", "string"],
  "string.link": ["markup.underline.link", "string.other.link", "constant.other.reference.link"],
  "string.escape": ["constant.character.escape"],
  variable: ["markup.inline.raw", "markup.raw", "string"],
  "variable.source": ["markup.raw", "markup.inline.raw", "string"],
  tag: ["entity.name.tag"],
  "attribute.name.html": ["entity.other.attribute-name"],
  "string.html": ["string"],
  "meta.separator": ["meta.separator", "markup.heading"],
};

// Workbench colors Monaco understands (others are ignored).
const COLOR_KEYS = [
  "editor.background",
  "editor.foreground",
  "editor.lineHighlightBackground",
  "editor.selectionBackground",
  "editor.inactiveSelectionBackground",
  "editor.findMatchBackground",
  "editor.findMatchHighlightBackground",
  "editorCursor.foreground",
  "editorLineNumber.foreground",
  "editorLineNumber.activeForeground",
  "editorIndentGuide.background",
  "editorWhitespace.foreground",
  "editorWidget.background",
  "editorGutter.background",
  "diffEditor.insertedTextBackground",
  "diffEditor.removedTextBackground",
  "scrollbarSlider.background",
  "scrollbarSlider.hoverBackground",
];

const HEX = /^#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i;

interface TokenSetting {
  foreground?: string;
  fontStyle?: string;
}

/** The settings of the most specific tokenColors rule matching scope. */
function lookup(theme: ThemeRegistrationRaw, scope: string): TokenSetting | null {
  let best: TokenSetting | null = null;
  let bestLen = -1;
  for (const rule of theme.tokenColors ?? theme.settings ?? []) {
    const raw = rule.scope;
    const selectors = Array.isArray(raw) ? raw : typeof raw === "string" ? raw.split(",") : [];
    for (const sel of selectors.map((x) => x.trim())) {
      if (sel.includes(" ")) continue; // descendant selectors: skip
      if ((scope === sel || scope.startsWith(`${sel}.`)) && sel.length > bestLen) {
        best = rule.settings as TokenSetting;
        bestLen = sel.length;
      }
    }
  }
  return best;
}

/**
 * A theme color as "#RRGGBB" / "#RRGGBBAA", or undefined if it is not hex.
 * Monaco rejects the short forms ("#fff", "#fffa") for token colors, and it
 * derives the default token colors from editor.foreground/background
 * (github-light has background "#fff"), so every color is expanded.
 */
export function normalizeHex(c: string | undefined): string | undefined {
  if (!c || !HEX.test(c)) return undefined;
  const h = c.slice(1).toLowerCase();
  if (h.length > 4) return `#${h}`;
  return `#${[...h].map((d) => d + d).join("")}`;
}

/** A token color without the leading "#". */
function hex(c: string | undefined): string | undefined {
  return normalizeHex(c)?.slice(1);
}

/** A Monaco theme (base vs / vs-dark plus the shiki theme's colors). */
export function monacoThemeFromShiki(theme: ThemeRegistrationRaw): editor.IStandaloneThemeData {
  const dark = theme.type !== "light";
  const colors: Record<string, string> = {};
  for (const k of COLOR_KEYS) {
    const c = normalizeHex(theme.colors?.[k]);
    if (c) colors[k] = c;
  }
  const fg = normalizeHex(theme.colors?.["editor.foreground"] ?? theme.fg);
  if (!colors["editor.foreground"] && fg) colors["editor.foreground"] = fg;
  const bg = normalizeHex(theme.colors?.["editor.background"] ?? theme.bg);
  if (!colors["editor.background"] && bg) colors["editor.background"] = bg;

  const rules: editor.ITokenThemeRule[] = [];
  if (colors["editor.foreground"]) {
    rules.push({ token: "", foreground: hex(colors["editor.foreground"]) });
  }
  for (const [token, scopes] of Object.entries(TOKEN_SCOPES)) {
    for (const scope of scopes) {
      const s = lookup(theme, scope);
      const foreground = hex(s?.foreground);
      if (!s || (!foreground && !s.fontStyle)) continue;
      rules.push({ token, foreground, fontStyle: s.fontStyle });
      break;
    }
  }
  return { base: dark ? "vs-dark" : "vs", inherit: true, colors, rules };
}
