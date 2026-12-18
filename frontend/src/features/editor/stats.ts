// Word, character and paragraph counts of a Markdown document, as a reader sees it:
// syntax (heading/list/quote markers, emphasis, link targets, table pipes, fences)
// is not counted, the text inside it is.

export interface DocStats {
  words: number;
  /** Characters of the visible text, spaces included, line breaks excluded. */
  characters: number;
  /** Blocks: runs of lines between blank lines; headings, list items and code blocks count once each. */
  paragraphs: number;
  /** Reading time in whole minutes (0 for an empty note). */
  minutes: number;
}

/** Average silent reading speed for prose. */
export const WORDS_PER_MINUTE = 220;

const FENCE = /^ {0,3}(`{3,}|~{3,})/;
const HEADING = /^ {0,3}#{1,6}(\s|$)/;
const LIST_ITEM = /^\s*(?:[-*+]|\d{1,9}[.)])\s+(?:\[[ xX]\]\s+)?/;
const QUOTE = /^ {0,3}(?:>\s?)+/;
const HR = /^ {0,3}([-*_])(\s*\1){2,}\s*$/;
const TABLE_DELIM = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;
const WORD = /[\p{L}\p{N}]+(?:['’_-][\p{L}\p{N}]+)*/gu;

/** Strips inline Markdown syntax from one line of prose. */
function inlineText(line: string): string {
  return (
    line
      // ![alt](url) → alt, [text](url) → text, [text][ref] → text
      .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
      .replace(/!?\[([^\]]*)\]\[[^\]]*\]/g, "$1")
      // <https://…> autolinks and stray HTML tags
      .replace(/<[^>\s]+>/g, "")
      // emphasis, strike, code ticks, escapes
      .replace(/[*_~`\\]+/g, "")
      // table cell separators
      .replace(/\s*\|\s*/g, " ")
      .trim()
  );
}

function countChars(s: string): number {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    // Count a surrogate pair (emoji, rare scripts) once.
    if (c < 0xdc00 || c > 0xdfff) n++;
  }
  return n;
}

export function documentStats(markdown: string): DocStats {
  let words = 0;
  let characters = 0;
  let paragraphs = 0;
  let fence: string | null = null;
  let inBlock = false;

  for (const raw of markdown.split("\n")) {
    const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    const fm = FENCE.exec(line);
    const marker = fm?.[1];
    if (fence !== null) {
      // Inside a code block: count its text verbatim, close on a matching fence.
      if (
        fm &&
        marker !== undefined &&
        marker[0] === fence[0] &&
        marker.length >= fence.length &&
        line.trim() === fm[0].trim()
      ) {
        fence = null;
        inBlock = false;
        continue;
      }
      words += line.match(WORD)?.length ?? 0;
      characters += countChars(line.trim());
      continue;
    }
    if (marker !== undefined) {
      fence = marker;
      paragraphs++;
      inBlock = true;
      continue;
    }
    if (line.trim() === "" || HR.test(line)) {
      inBlock = false;
      continue;
    }
    if (line.includes("-") && TABLE_DELIM.test(line)) continue;
    let text = line.replace(QUOTE, "");
    const heading = HEADING.test(text);
    const item = LIST_ITEM.test(text);
    if (heading) text = text.replace(/^\s*#+\s*/, "").replace(/\s#+\s*$/, "");
    else if (item) text = text.replace(LIST_ITEM, "");
    text = inlineText(text);
    if (heading || item || !inBlock) paragraphs++;
    // A heading ends its block: the next line starts a new paragraph.
    inBlock = !heading;
    words += text.match(WORD)?.length ?? 0;
    characters += countChars(text);
  }

  return {
    words,
    characters,
    paragraphs,
    minutes: words === 0 ? 0 : Math.max(1, Math.round(words / WORDS_PER_MINUTE)),
  };
}

export interface SelectionStats {
  words: number;
  /** Unicode code points, spaces and line breaks included. */
  characters: number;
}

/**
 * Word and character count of the selected text (one string per selection,
 * multi-cursor included): words are runs of non-whitespace, characters are
 * code points. Unlike documentStats it counts the raw text, syntax included.
 */
export function selectionStats(texts: readonly string[]): SelectionStats {
  let words = 0;
  let characters = 0;
  for (const t of texts) {
    if (t === "") continue;
    words += t.match(/[^\s]+/gu)?.length ?? 0;
    characters += countChars(t);
  }
  return { words, characters };
}
