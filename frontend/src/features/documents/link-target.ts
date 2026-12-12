// Link hover preview helpers: which note a link names, and the first lines
// of a note as plain text.

export type LinkTarget = { kind: "id"; id: number } | { kind: "path"; splat: string };

/** In-app note links: /d/<id> and /docs/<path>. */
export const NOTE_LINK = /^\/(?:docs|d)\//;

/**
 * The note an in-app href names: "/d/42" → id 42, "/docs/a/b/c#x" → path
 * "a/b/c" (still %-encoded; parseDocumentPath decodes it). Null otherwise.
 */
export function parseLinkTarget(href: string): LinkTarget | null {
  const path = href.split(/[?#]/, 1)[0] ?? "";
  const id = /^\/d\/(\d+)\/?$/.exec(path);
  if (id) return { kind: "id", id: Number(id[1]) };
  if (!path.startsWith("/docs/")) return null;
  const splat = path.slice("/docs/".length).replace(/\/+$/, "");
  return splat ? { kind: "path", splat } : null;
}

const FENCE = /^(`{3,}|~{3,})/;
const TABLE_RULE = /^(?=.*\|)(?=.*-)[\s:|-]+$/;
const HR = /^([-*_])(\s*\1){2,}$/;

/** One Markdown line as plain text (block markers, emphasis, link targets and images removed). */
function plainLine(line: string): string {
  return line
    .replace(/^(>\s?)+/, "")
    .replace(/^#{1,6}\s+/, "")
    .replace(/^([-*+]|\d+[.)])\s+(\[[ xX]\]\s+)?/, "")
    .replace(/!\[[^\]]*\]\([^)]*\)/g, "")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\*\*|__|~~|`|\*/g, "")
    .replace(/\s*\|\s*/g, " ")
    .replace(/\s+/g, " ")
    .trim();
}

/**
 * The first lines of a note as plain text: fenced code, rules and table
 * separators skipped, a leading heading that repeats the title dropped,
 * each line cut at maxChars.
 */
export function previewExcerpt(
  content: string,
  title: string,
  maxLines = 3,
  maxChars = 180,
): string[] {
  const out: string[] = [];
  let fence: string | null = null;
  for (const raw of content.split("\n")) {
    const line = raw.trim();
    const f = FENCE.exec(line);
    if (fence !== null) {
      if (f && f[1]?.[0] === fence[0] && (f[1]?.length ?? 0) >= fence.length) fence = null;
      continue;
    }
    if (f) {
      fence = f[1] ?? null;
      continue;
    }
    if (TABLE_RULE.test(line) || HR.test(line)) continue;
    const text = plainLine(line);
    if (!text) continue;
    if (out.length === 0 && /^#/.test(line) && text.toLowerCase() === title.trim().toLowerCase()) {
      continue;
    }
    out.push(text.length > maxChars ? `${text.slice(0, maxChars - 1).trimEnd()}…` : text);
    if (out.length >= maxLines) break;
  }
  return out;
}
