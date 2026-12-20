// Tag suggestions for the search palette. Tags are flat: "/" is part of a
// name, so "linux/arch" is one tag (decided 2026-12-19).
import type { TagCount } from "@/lib/api/types";

/**
 * The word of a search query that tag suggestions are made for: its last
 * word while the caret is still in it (no trailing space). start is its
 * offset in query; hash tells whether it was typed as "#word".
 */
export function tagSuggestTerm(
  query: string,
): { start: number; term: string; hash: boolean } | null {
  const m = /(#?)([A-Za-z0-9_/-]*)$/.exec(query);
  if (!m) return null;
  const start = query.length - m[0].length;
  if (start > 0 && !/\s/.test(query[start - 1] ?? "")) return null;
  const hash = m[1] === "#";
  const term = (m[2] ?? "").toLowerCase();
  if (!hash && term === "") return null;
  return { start, term, hash };
}

/**
 * Tags matching term, best first: the tag or a "/"-separated part of it
 * starts with it, then it occurs anywhere; ties by note count, then by tag. An empty term
 * lists the most used tags. exclude is left out (a tag already filtering).
 */
export function suggestTags(
  items: readonly TagCount[],
  term: string,
  limit: number,
  exclude = "",
): TagCount[] {
  const t = term.toLowerCase();
  const rank = (tag: string) =>
    t === "" ? 0 : tag.startsWith(t) || tag.includes(`/${t}`) ? 0 : tag.includes(t) ? 1 : -1;
  return items
    .map((it) => ({ it, r: it.tag === exclude ? -1 : rank(it.tag) }))
    .filter((x) => x.r >= 0)
    .sort((a, b) => a.r - b.r || b.it.count - a.it.count || (a.it.tag < b.it.tag ? -1 : 1))
    .slice(0, limit)
    .map((x) => x.it);
}
