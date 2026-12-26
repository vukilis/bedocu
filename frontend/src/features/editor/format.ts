// Markdown formatting actions as pure functions over (text, selection).
// The Monaco adapter (MarkdownEditor) turns the result into one undoable edit.

export interface TextState {
  text: string;
  /** Selection as offsets into text; start <= end. */
  start: number;
  end: number;
}

export type FormatAction =
  | "bold"
  | "italic"
  | "strike"
  | "code"
  | "h1"
  | "h2"
  | "h3"
  | "link"
  | "image"
  | "codeblock"
  | "quote"
  | "bullet"
  | "numbered"
  | "task"
  | "table"
  | "hr";

function replace(s: TextState, from: number, to: number, insert: string): string {
  return s.text.slice(0, from) + insert + s.text.slice(to);
}

/**
 * Inserts block as a paragraph of its own at the line of the selection's end:
 * in place of an empty line, else below it, with empty lines around. The
 * caret ends after it.
 */
export function insertParagraph(s: TextState, block: string): TextState {
  const eol = s.text.indexOf("\n", s.end);
  const to = eol < 0 ? s.text.length : eol;
  const line = s.text.lastIndexOf("\n", s.end - 1) + 1;
  const from = s.text.slice(line, to).trim() === "" ? line : to;
  const before = s.text.slice(0, from).replace(/[^\S\n]+$/, "");
  const after = s.text.slice(to);
  const gap = (n: number) => "\n".repeat(Math.max(0, n));
  const lead = before.trim() === "" ? "" : gap(2 - (/\n*$/.exec(before)?.[0].length ?? 0));
  const trail = after.trim() === "" ? "" : gap(2 - (/^\n*/.exec(after)?.[0].length ?? 0));
  const end = before.length + lead.length + block.length;
  return { text: before + lead + block + trail + after, start: end, end };
}

/** Wraps the selection in before/after, or unwraps it if it is already wrapped. */
export function wrap(s: TextState, before: string, after: string, placeholder: string): TextState {
  const sel = s.text.slice(s.start, s.end);
  // Selection includes the markers: **bold** → bold.
  if (sel.length >= before.length + after.length && sel.startsWith(before) && sel.endsWith(after)) {
    const inner = sel.slice(before.length, sel.length - after.length);
    return { text: replace(s, s.start, s.end, inner), start: s.start, end: s.start + inner.length };
  }
  // Markers just outside the selection: **|bold|** → bold.
  if (
    s.text.slice(s.start - before.length, s.start) === before &&
    s.text.slice(s.end, s.end + after.length) === after &&
    s.start - before.length >= 0
  ) {
    const from = s.start - before.length;
    return {
      text: replace(s, from, s.end + after.length, sel),
      start: from,
      end: from + sel.length,
    };
  }
  const inner = sel || placeholder;
  const start = s.start + before.length;
  return {
    text: replace(s, s.start, s.end, before + inner + after),
    start,
    end: start + inner.length,
  };
}

const LINE_PATTERNS = {
  heading: /^#{1,6}\s+/,
  quote: /^>\s?/,
  task: /^[-*+]\s+\[[ xX]\]\s+/,
  bullet: /^[-*+]\s+/,
  numbered: /^\d+[.)]\s+/,
} as const;

type LineKind = "h1" | "h2" | "h3" | "quote" | "bullet" | "numbered" | "task";

function hasKind(body: string, kind: LineKind): boolean {
  switch (kind) {
    case "h1":
    case "h2":
    case "h3":
      return /^(#{1,6})\s+/.exec(body)?.[1]?.length === Number(kind[1]);
    case "bullet":
      return LINE_PATTERNS.bullet.test(body) && !LINE_PATTERNS.task.test(body);
    default:
      return LINE_PATTERNS[kind].test(body);
  }
}

/** Removes any heading or list/quote marker of the same family as kind. */
function stripMarker(body: string, kind: LineKind): string {
  if (kind === "h1" || kind === "h2" || kind === "h3")
    return body.replace(LINE_PATTERNS.heading, "");
  if (kind === "quote") return body.replace(LINE_PATTERNS.quote, "");
  return body
    .replace(LINE_PATTERNS.task, "")
    .replace(LINE_PATTERNS.bullet, "")
    .replace(LINE_PATTERNS.numbered, "");
}

function marker(kind: LineKind, i: number): string {
  switch (kind) {
    case "h1":
      return "# ";
    case "h2":
      return "## ";
    case "h3":
      return "### ";
    case "quote":
      return "> ";
    case "bullet":
      return "- ";
    case "numbered":
      return `${i + 1}. `;
    case "task":
      return "- [ ] ";
  }
}

/**
 * Toggles a line marker on lines: if every non-empty line already has it, it
 * is removed; otherwise each line gets it (replacing a marker of the same
 * family, e.g. bullet → numbered). Indentation is kept for lists and quotes.
 */
export function toggleLinePrefix(lines: string[], kind: LineKind): string[] {
  const parts = lines.map((l) => {
    const isHeading = kind === "h1" || kind === "h2" || kind === "h3";
    const indent = isHeading ? "" : (/^\s*/.exec(l)?.[0] ?? "");
    return { indent, body: l.slice(indent.length) };
  });
  const relevant = parts.filter((p) => p.body.trim() !== "");
  const all = relevant.length > 0 && relevant.every((p) => hasKind(p.body, kind));
  let n = 0;
  return parts.map(({ indent, body }) => {
    if (all) return indent + stripMarker(body, kind);
    if (body.trim() === "" && lines.length > 1) return indent + body;
    return indent + marker(kind, n++) + stripMarker(body, kind);
  });
}

/** Applies a line action to every line touched by the selection; selects the result. */
function lineAction(s: TextState, kind: LineKind): TextState {
  const from = s.text.lastIndexOf("\n", s.start - 1) + 1;
  // A selection ending at the start of a line does not include that line.
  const endAt = s.end > s.start && s.text[s.end - 1] === "\n" ? s.end - 1 : s.end;
  let to = s.text.indexOf("\n", endAt);
  if (to < 0) to = s.text.length;
  const lines = s.text.slice(from, to).split("\n");
  const out = toggleLinePrefix(lines, kind).join("\n");
  if (s.start === s.end && lines.length === 1) {
    // Keep the caret on the same character of the line.
    const caret = Math.max(from, s.start + out.length - (to - from));
    return { text: replace(s, from, to, out), start: caret, end: caret };
  }
  return { text: replace(s, from, to, out), start: from, end: from + out.length };
}

/**
 * Inserts a block on its own lines. blankBefore adds an empty line before it
 * (needed for "---", which would otherwise turn the previous line into a heading).
 */
function insertBlock(
  s: TextState,
  block: string,
  select: [number, number],
  blankBefore: boolean,
): TextState {
  const before = s.text.slice(0, s.start);
  const after = s.text.slice(s.end);
  let pre = "";
  if (before !== "" && !before.endsWith("\n")) pre = "\n";
  if (blankBefore && before !== "" && !(before + pre).endsWith("\n\n")) pre += "\n";
  const post = after === "" || after.startsWith("\n") ? "" : "\n";
  const start = s.start + pre.length;
  return {
    text: before + pre + block + post + after,
    start: start + select[0],
    end: start + select[1],
  };
}

const URL_RE = /^(https?:\/\/|mailto:)\S+$/i;

/** Applies a toolbar action. */
export function applyFormat(s: TextState, action: FormatAction): TextState {
  const sel = s.text.slice(s.start, s.end);
  switch (action) {
    case "bold":
      return wrap(s, "**", "**", "bold text");
    case "italic":
      return wrap(s, "_", "_", "italic text");
    case "strike":
      return wrap(s, "~~", "~~", "strikethrough");
    case "code":
      return wrap(s, "`", "`", "code");
    case "link":
    case "image": {
      const bang = action === "image" ? "!" : "";
      if (URL_RE.test(sel.trim())) {
        const text = `${bang}[](${sel.trim()})`;
        const caret = s.start + bang.length + 1;
        return { text: replace(s, s.start, s.end, text), start: caret, end: caret };
      }
      const label = sel || (action === "image" ? "alt text" : "link text");
      const text = `${bang}[${label}](url)`;
      const urlAt = s.start + bang.length + label.length + 3;
      return { text: replace(s, s.start, s.end, text), start: urlAt, end: urlAt + 3 };
    }
    case "codeblock": {
      const body = sel.replace(/\n$/, "");
      const block = `\`\`\`\n${body}\n\`\`\``;
      // Caret right after the opening fence, ready for the language name.
      return insertBlock(s, block, [3, 3], false);
    }
    case "table": {
      const block = "| Column 1 | Column 2 |\n| -------- | -------- |\n| Cell     | Cell     |";
      return insertBlock(s, block, [2, 10], true);
    }
    case "hr":
      return insertBlock(s, "---", [3, 3], true);
    default:
      return lineAction(s, action);
  }
}
