import type { SnippetPart } from "@/lib/api/types";

/** Same limits as the backend (notes.MaxSearchTerms, maxSearchTermLen). */
const MAX_TERMS = 8;
const MAX_TERM_LEN = 64;

const WORD = /[\p{L}\p{N}]+/gu;

/**
 * Folds a word like the search index: lower case, diacritics removed
 * (unicode61 remove_diacritics), and đ → d, which has no decomposition.
 */
export function foldWord(w: string): string {
  return w.normalize("NFD").replace(/\p{M}/gu, "").replace(/[đĐ]/g, "d").toLowerCase();
}

/** The query's words, folded, as the backend splits them (FTSQuery). */
export function queryTerms(q: string): string[] {
  return (q.match(WORD) ?? [])
    .slice(0, MAX_TERMS)
    .map((w) => foldWord([...w].slice(0, MAX_TERM_LEN).join("")));
}

/**
 * Splits `title` into parts, marking every word that starts with one of the
 * query terms (the search uses prefix terms, so "dor" marks "Đorđe"). Words
 * are marked whole, like the server marks snippet hits.
 */
export function highlightTitle(title: string, query: string): SnippetPart[] {
  const terms = queryTerms(query);
  const parts: SnippetPart[] = [];
  const push = (text: string, match: boolean) => {
    if (text === "") return;
    const last = parts[parts.length - 1];
    if (last && last.match === match) last.text += text;
    else parts.push({ text, match });
  };
  let at = 0;
  if (terms.length > 0) {
    for (const m of title.matchAll(WORD)) {
      const word = foldWord(m[0]);
      if (!terms.some((t) => word.startsWith(t))) continue;
      push(title.slice(at, m.index), false);
      push(m[0], true);
      at = m.index + m[0].length;
    }
  }
  push(title.slice(at), false);
  return parts;
}
