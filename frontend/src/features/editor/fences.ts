// Fence info strings and the code figures of install / diagram notes.
// Kept free of markdown-it so the Preview's click handler can use it cheaply.

/**
 * A fence info string: the first word is the language, then space-separated
 * `key=value` attributes or bare flags ("bash os=linux nostep").
 */
export interface FenceInfo {
  /** Lower case; "" when the fence has no info string. */
  lang: string;
  attrs: Record<string, string>;
  flags: Set<string>;
}

export function parseFenceInfo(info: string): FenceInfo {
  const [first = "", ...rest] = info.trim().split(/\s+/);
  const out: FenceInfo = { lang: first.toLowerCase(), attrs: {}, flags: new Set() };
  for (const word of rest) {
    const eq = word.indexOf("=");
    if (eq > 0) out.attrs[word.slice(0, eq).toLowerCase()] = word.slice(eq + 1);
    else if (word !== "") out.flags.add(word.toLowerCase());
  }
  return out;
}

/** Fence languages that are shell commands: steps in install notes. */
export const SHELL_LANGS: ReadonlySet<string> = new Set([
  "bash",
  "sh",
  "shell",
  "zsh",
  "fish",
  "console",
  "terminal",
  "powershell",
  "ps1",
  "pwsh",
  "cmd",
  "bat",
]);

/** Fence languages shown as diagram sources in diagram notes. */
export const DIAGRAM_LANGS: ReadonlySet<string> = new Set([
  "mermaid",
  "plantuml",
  "d2",
  "dot",
  "graphviz",
]);

/** The diagram language the Preview renders to SVG (in every note type). */
export const MERMAID = "mermaid";

/** Session transcripts: copying keeps only the commands. */
const TRANSCRIPT_LANGS: ReadonlySet<string> = new Set(["console", "terminal"]);

const OS_LABELS: Record<string, string> = {
  linux: "Linux",
  macos: "macOS",
  mac: "macOS",
  osx: "macOS",
  darwin: "macOS",
  windows: "Windows",
  win: "Windows",
};

/** The header label of a shell step: "Linux · bash", or just "bash" without os=. */
export function shellLabel(info: FenceInfo): string {
  const os = info.attrs.os;
  if (!os) return info.lang;
  return `${OS_LABELS[os.toLowerCase()] ?? os} · ${info.lang}`;
}

/** Whether a shell fence counts as a numbered step (the `nostep` flag opts out). */
export function isStep(info: FenceInfo): boolean {
  return !info.flags.has("nostep");
}

const PROMPT_RE = /^\s*[$#](?: |$)/;

/**
 * The commands of a console transcript: prompts ("$ ", "# ") stripped and
 * output lines (no prompt) dropped; a line ending in "\" continues onto the
 * next one. A block without a single prompt is returned unchanged.
 */
export function stripConsole(code: string): string {
  const lines = code.replace(/\n+$/, "").split("\n");
  if (!lines.some((l) => PROMPT_RE.test(l) && l.trim().length > 1)) return code.replace(/\n+$/, "");
  const out: string[] = [];
  let continued = false;
  for (const line of lines) {
    if (continued) {
      out.push(line);
    } else if (PROMPT_RE.test(line)) {
      const cmd = line.replace(PROMPT_RE, "");
      if (cmd.trim() === "") continue;
      out.push(cmd);
    } else {
      continue;
    }
    continued = line.endsWith("\\");
  }
  return out.join("\n");
}

/** What the Copy button of a code figure puts on the clipboard. */
export function copyText(lang: string, code: string): string {
  return TRANSCRIPT_LANGS.has(lang) ? stripConsole(code) : code.replace(/\n+$/, "");
}
