// Task list items ("- [ ] todo" / "- [x] done") in a note's Markdown source:
// toggling one line (clickable checkboxes in the read view) and counting
// progress (todo notes). Pure string helpers, no markdown-it.

/**
 * A task item line: optional indent and blockquote markers, a bullet
 * (-, *, +) or ordered (1. / 1)) marker, then [ ], [x] or [X] and text.
 * Group 1 is everything before the box, group 2 the mark.
 */
const TASK_RE = /^((?:[ \t]*>)*[ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]+)\[([ xX])\](?=[ \t]+\S)/;

/** An opening or closing code fence (``` or ~~~, 3 or more), possibly indented. */
const FENCE_RE = /^(?:[ \t]*>)*[ \t]*(`{3,}|~{3,})/;

/** Line indexes (0-based) that lie inside fenced code, fence lines included. */
function fencedLines(lines: readonly string[]): Set<number> {
  const out = new Set<number>();
  let open: string | null = null;
  for (let i = 0; i < lines.length; i++) {
    const m = FENCE_RE.exec(lines[i] ?? "");
    if (open === null) {
      if (m?.[1]) {
        open = m[1];
        out.add(i);
      }
      continue;
    }
    out.add(i);
    // A closing fence: the same character, at least as long, nothing after it.
    const f = m?.[1];
    const rest = f ? (lines[i] ?? "").slice((m?.index ?? 0) + (m?.[0].length ?? 0)) : "";
    if (f && f[0] === open[0] && f.length >= open.length && rest.trim() === "") open = null;
  }
  return out;
}

/**
 * Flips the task box on `line` (0-based, as markdown-it's token map counts):
 * [ ] → [x], [x]/[X] → [ ]. Returns the new content, or null when that line
 * is not a task item (or lies in fenced code), so the caller can refetch.
 */
export function toggleTaskLine(content: string, line: number): string | null {
  const lines = content.split("\n");
  const text = lines[line];
  if (text === undefined || !Number.isInteger(line) || line < 0) return null;
  const m = TASK_RE.exec(text);
  if (!m || fencedLines(lines).has(line)) return null;
  const prefix = m[1] ?? "";
  const mark = m[2] === " " ? "x" : " ";
  lines[line] = `${prefix}[${mark}]${text.slice(prefix.length + 3)}`;
  return lines.join("\n");
}

/** Done and total task items, fenced code skipped. */
export function taskProgress(content: string): { done: number; total: number } {
  const lines = content.split("\n");
  const fenced = fencedLines(lines);
  let done = 0;
  let total = 0;
  for (let i = 0; i < lines.length; i++) {
    if (fenced.has(i)) continue;
    const m = TASK_RE.exec(lines[i] ?? "");
    if (!m) continue;
    total++;
    if (m[2] !== " ") done++;
  }
  return { done, total };
}
