// Keyboard shortcuts: the built-in defaults, the user's overrides (the
// `shortcuts` preference, action id → combo, "" = disabled) and matching.
// Pure, no React and no icons: the app shell's handlers import it.
//
// A combo is `[Mod+][Alt+][Shift+]<Key>` in that order (Go: prefs.validCombo).
// Mod is Cmd on macOS and Ctrl elsewhere. Keys: A–Z, 0–9, F1–F12 and the
// punctuation in PUNCT, matched by `KeyboardEvent.code` so Shift+7 stays "7"
// whatever the layout prints.

export type ShortcutScope = "global" | "read" | "sidebar" | "editor";

export interface ShortcutDef {
  id: string;
  label: string;
  scope: ShortcutScope;
  /** The built-in combo. */
  combo: string;
}

/** Keep the ids in sync with prefs.ShortcutActions in the Go backend. */
export const SHORTCUTS = [
  { id: "search", label: "Search notes", scope: "global", combo: "Mod+K" },
  { id: "toggle_sidebar", label: "Show or hide the sidebar", scope: "global", combo: "Mod+B" },
  { id: "tags", label: "Show tags in the sidebar", scope: "global", combo: "Mod+Alt+T" },
  {
    id: "shortcuts_help",
    label: "Show keyboard shortcuts",
    scope: "global",
    combo: "Mod+/",
  },
  // Not Alt+W/P/C/R/L: the editor's Find takes those while it is focused.
  { id: "tab_next", label: "Next tab", scope: "global", combo: "Alt+." },
  { id: "tab_prev", label: "Previous tab", scope: "global", combo: "Alt+," },
  { id: "tab_close", label: "Close the tab", scope: "global", combo: "Alt+X" },
  { id: "tab_reopen", label: "Reopen the last closed tab", scope: "global", combo: "Alt+Z" },
  { id: "tab_pin", label: "Pin or unpin the tab", scope: "global", combo: "Alt+I" },
  { id: "edit", label: "Edit the note", scope: "read", combo: "E" },
  { id: "rename", label: "Rename the focused row", scope: "sidebar", combo: "F2" },
  { id: "save", label: "Save", scope: "editor", combo: "Mod+S" },
  { id: "bold", label: "Bold", scope: "editor", combo: "Mod+B" },
  { id: "italic", label: "Italic", scope: "editor", combo: "Mod+I" },
  { id: "strike", label: "Strikethrough", scope: "editor", combo: "Mod+Shift+X" },
  { id: "code", label: "Inline code", scope: "editor", combo: "Mod+E" },
  { id: "link", label: "Link", scope: "editor", combo: "Mod+K" },
  { id: "codeblock", label: "Code block", scope: "editor", combo: "Mod+Alt+C" },
  { id: "h1", label: "Heading 1", scope: "editor", combo: "Mod+Alt+1" },
  { id: "h2", label: "Heading 2", scope: "editor", combo: "Mod+Alt+2" },
  { id: "h3", label: "Heading 3", scope: "editor", combo: "Mod+Alt+3" },
  { id: "numbered", label: "Numbered list", scope: "editor", combo: "Mod+Shift+7" },
  { id: "bullet", label: "Bullet list", scope: "editor", combo: "Mod+Shift+8" },
  { id: "task", label: "Task list", scope: "editor", combo: "Mod+Shift+9" },
  { id: "quote", label: "Quote", scope: "editor", combo: "Mod+Shift+." },
] as const satisfies readonly ShortcutDef[];

export type ShortcutId = (typeof SHORTCUTS)[number]["id"];

/** Action id → effective combo ("" = disabled). */
export type ShortcutMap = Record<ShortcutId, string>;

export const SCOPE_LABELS: Record<ShortcutScope, string> = {
  global: "Everywhere",
  read: "Read view",
  sidebar: "Sidebar",
  editor: "Editor",
};

/** Fixed keys (not rebindable), listed so every shortcut list is complete. */
export const FIXED_SHORTCUTS: Partial<Record<ShortcutScope, [keys: string, label: string][]>> = {
  editor: [["Esc", "Leave fullscreen, else close the editor"]],
};

export const isMac =
  typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);

/** Punctuation keys: the combo character → `KeyboardEvent.code` (also Monaco's KeyCode name). */
const PUNCT: Record<string, string> = {
  ".": "Period",
  ",": "Comma",
  "/": "Slash",
  ";": "Semicolon",
  "'": "Quote",
  "[": "BracketLeft",
  "]": "BracketRight",
  "-": "Minus",
  "=": "Equal",
  "\\": "Backslash",
  "`": "Backquote",
};
const PUNCT_BY_CODE = Object.fromEntries(Object.entries(PUNCT).map(([k, v]) => [v, k]));

export interface ParsedCombo {
  mod: boolean;
  alt: boolean;
  shift: boolean;
  /** The key as written in the combo ("B", "7", "F2", "."). */
  key: string;
  /** Its `KeyboardEvent.code` ("KeyB", "Digit7", "F2", "Period"). */
  code: string;
}

function keyCode(key: string): string | null {
  if (/^[A-Z]$/.test(key)) return `Key${key}`;
  if (/^[0-9]$/.test(key)) return `Digit${key}`;
  if (/^F([1-9]|1[0-2])$/.test(key)) return key;
  return PUNCT[key] ?? null;
}

/** Parses a combo; null if it isn't one (wrong order, unknown key, empty). */
export function parseCombo(combo: string): ParsedCombo | null {
  let rest = combo;
  const take = (p: string) => {
    if (!rest.startsWith(p) || rest.length === p.length) return false;
    rest = rest.slice(p.length);
    return true;
  };
  const mod = take("Mod+");
  const alt = take("Alt+");
  const shift = take("Shift+");
  const code = keyCode(rest);
  return code ? { mod, alt, shift, key: rest, code } : null;
}

/** The combo a key event spells, or null for a lone modifier or an unsupported key. */
export function comboFromEvent(
  e: Pick<KeyboardEvent, "code" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">,
): string | null {
  let key: string | null = null;
  if (/^Key[A-Z]$/.test(e.code)) key = e.code.slice(3);
  else if (/^Digit[0-9]$/.test(e.code)) key = e.code.slice(5);
  else if (/^F([1-9]|1[0-2])$/.test(e.code)) key = e.code;
  else key = PUNCT_BY_CODE[e.code] ?? null;
  if (!key) return null;
  // The other platform modifier (Ctrl on macOS, Meta elsewhere) isn't part of
  // any combo, so a combo with it can't be recorded.
  if (isMac ? e.ctrlKey : e.metaKey) return null;
  const mod = isMac ? e.metaKey : e.ctrlKey;
  return `${mod ? "Mod+" : ""}${e.altKey ? "Alt+" : ""}${e.shiftKey ? "Shift+" : ""}${key}`;
}

/** True when the event is exactly `combo` (no extra modifiers). "" never matches. */
export function matchesCombo(
  e: Pick<KeyboardEvent, "code" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">,
  combo: string,
): boolean {
  return combo !== "" && comboFromEvent(e) === combo;
}

/** A combo for people: "Ctrl+Shift+X" / "⌘⇧X"; "" → "". */
export function formatCombo(combo: string, mac = isMac): string {
  const p = parseCombo(combo);
  if (!p) return "";
  if (mac) return `${p.mod ? "⌘" : ""}${p.alt ? "⌥" : ""}${p.shift ? "⇧" : ""}${p.key}`;
  return [p.mod && "Ctrl", p.alt && "Alt", p.shift && "Shift", p.key].filter(Boolean).join("+");
}

/** The `aria-keyshortcuts` value of a combo ("Control+K", "Meta+K"). */
export function ariaCombo(combo: string): string | undefined {
  const p = parseCombo(combo);
  if (!p) return undefined;
  return [p.mod && (isMac ? "Meta" : "Control"), p.alt && "Alt", p.shift && "Shift", p.key]
    .filter(Boolean)
    .join("+");
}

/** The defaults with the user's overrides on top; unknown ids and bad combos are ignored. */
export function resolveShortcuts(overrides: Record<string, string> | undefined): ShortcutMap {
  const out = {} as ShortcutMap;
  for (const s of SHORTCUTS) {
    const o = overrides?.[s.id];
    out[s.id] = o !== undefined && (o === "" || parseCombo(o)) ? o : s.combo;
  }
  return out;
}

export const DEFAULT_SHORTCUTS: ShortcutMap = resolveShortcuts(undefined);

/** Scopes whose shortcuts fire while the user types, so a combo needs Mod, Alt or an F key. */
const TYPING_SCOPES: readonly ShortcutScope[] = ["global", "editor"];

/**
 * Why `combo` can't be used for `id` given the other effective shortcuts,
 * or null if it can. Global and editor shortcuts share keys on purpose (the
 * editor's Bold wins over the sidebar toggle while it is focused), so only
 * a clash within one scope counts.
 */
export function comboProblem(id: ShortcutId, combo: string, current: ShortcutMap): string | null {
  if (combo === "") return null;
  const p = parseCombo(combo);
  if (!p) return "Not a supported key combination.";
  const def = SHORTCUTS.find((s) => s.id === id);
  if (!def) return "Unknown shortcut.";
  if (TYPING_SCOPES.includes(def.scope) && !p.mod && !p.alt && !/^F\d/.test(p.key)) {
    return `Use ${isMac ? "⌘" : "Ctrl"} or ${isMac ? "⌥" : "Alt"} (or an F key): a plain key would type text.`;
  }
  const clash = SHORTCUTS.find(
    (s) => s.id !== id && s.scope === def.scope && current[s.id] === combo,
  );
  return clash ? `Already used by “${clash.label}”.` : null;
}

/** Only the entries that differ from the defaults (what the preference stores). */
export function shortcutOverrides(map: ShortcutMap): Record<string, string> {
  const out: Record<string, string> = {};
  for (const s of SHORTCUTS) if (map[s.id] !== s.combo) out[s.id] = map[s.id];
  return out;
}
