// "#tag" in a note. Mirrors the server's parser (internal/notes/tags.go:
// tagNames): a tag starts at a word, is [A-Za-z0-9][A-Za-z0-9_/-]{0,49},
// must not run into another letter or digit ("#beleške" is no tag), drops
// trailing "/", "-", "_", is stored lower case and needs an ASCII letter.
// Tags are flat: "/" is part of the name, "linux/arch" is one tag.

/** At most this many tags count per note. */
export const MAX_TAGS = 64;

/** Characters (besides letters and digits) that may not come right before "#". */
const NOT_BEFORE = new Set(["_", "/", "&", "#", "\\", "-"]);
const LETTER_OR_DIGIT = /[\p{L}\p{N}]/u;
const TAG_CHAR = /[A-Za-z0-9_/-]/;
const TAG_START = /[A-Za-z0-9]/;
const MAX_LEN = 50;

export interface TagMatch {
  /** Offset of the "#". */
  start: number;
  /** Offset after the (trimmed) tag. */
  end: number;
  /** Lower case. */
  tag: string;
}

/** The code point that ends right before offset i ("" at the start). */
function charBefore(text: string, i: number): string {
  if (i <= 0) return "";
  const c = text.charCodeAt(i - 1);
  if (c >= 0xdc00 && c <= 0xdfff && i >= 2) return text.slice(i - 2, i);
  return text.charAt(i - 1);
}

/** The code point that starts at offset i ("" at the end). */
function charAt(text: string, i: number): string {
  const cp = text.codePointAt(i);
  return cp === undefined ? "" : String.fromCodePoint(cp);
}

/** The tags written in one run of text (no code or link targets in it). */
export function findTags(text: string): TagMatch[] {
  if (!text.includes("#")) return [];
  const out: TagMatch[] = [];
  for (let i = text.indexOf("#"); i !== -1; i = text.indexOf("#", i + 1)) {
    const prev = charBefore(text, i);
    if (prev !== "" && (LETTER_OR_DIGIT.test(prev) || NOT_BEFORE.has(prev))) continue;
    if (!TAG_START.test(text.charAt(i + 1))) continue;
    let j = i + 2;
    while (j < text.length && j - i - 1 < MAX_LEN && TAG_CHAR.test(text.charAt(j))) j++;
    const next = charAt(text, j);
    if (next !== "" && (LETTER_OR_DIGIT.test(next) || TAG_CHAR.test(next))) continue;
    const raw = text.slice(i + 1, j).replace(/[/_-]+$/, "");
    if (!/[A-Za-z]/.test(raw)) continue;
    out.push({ start: i, end: i + 1 + raw.length, tag: raw.toLowerCase() });
    i = j - 1;
  }
  return out;
}

const FENCE_RE = /^ {0,3}(`{3,}|~{3,})/;
const CODE_SPAN_RE = /(`+)[^`]*?(`+)/g;
const INLINE_LINK_RE = /\]\(\s*(<[^>\n]*>|[^\s)]+)/g;
const REF_DEF_RE = /^ {0,3}\[[^\]\n]+\]:[ \t]*(<[^>\n]*>|\S+)/;

/**
 * The distinct tags of a note's Markdown (lower case, first seen first, at
 * most MAX_TAGS), skipping fenced and inline code, link targets and
 * reference definitions.
 */
export function tagNames(content: string): string[] {
  if (!content.includes("#")) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  let fence = "";
  for (const line of content.split("\n")) {
    const m = FENCE_RE.exec(line);
    if (m) {
      const marker = m[1] ?? "";
      if (fence === "") fence = marker;
      else if (
        marker[0] === fence[0] &&
        marker.length >= fence.length &&
        line
          .trim()
          .replace(new RegExp(`^\\${marker[0]}+`), "")
          .trim() === ""
      ) {
        fence = "";
      }
      continue;
    }
    if (fence !== "" || !line.includes("#")) continue;
    if (REF_DEF_RE.test(line)) continue;
    const text = line.replace(CODE_SPAN_RE, " ").replace(INLINE_LINK_RE, "](");
    for (const t of findTags(text)) {
      if (seen.has(t.tag)) continue;
      seen.add(t.tag);
      out.push(t.tag);
      if (out.length >= MAX_TAGS) return out;
    }
  }
  return out;
}

/**
 * The "#query" the caret is in (text = the line up to the caret), or null:
 * a "#" at a word start followed only by tag characters. start is the offset
 * of the "#" in text.
 */
export function tagQueryAt(text: string): { start: number; query: string } | null {
  const m = /#([A-Za-z0-9_/-]{0,50})$/.exec(text);
  if (!m) return null;
  const start = text.length - m[0].length;
  const prev = charBefore(text, start);
  if (prev !== "" && (LETTER_OR_DIGIT.test(prev) || NOT_BEFORE.has(prev))) return null;
  return { start, query: (m[1] ?? "").toLowerCase() };
}

/**
 * Splits a search query into its words and its "#tag" words: the first tag
 * filters the search (GET /search?tag=), every "#tag" word is dropped from q.
 */
export function splitSearchTags(query: string): { q: string; tag: string } {
  let tag = "";
  const words: string[] = [];
  for (const w of query.split(/\s+/)) {
    if (w === "") continue;
    const found = w.startsWith("#") ? findTags(w) : [];
    if (found.length === 1 && found[0]?.start === 0 && found[0].end === w.length) {
      if (tag === "") tag = found[0].tag;
      continue;
    }
    words.push(w);
  }
  return { q: words.join(" "), tag };
}
