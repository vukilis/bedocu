// Custom emojis: ":name:" renders as the uploaded image (names as on the
// server: [a-z0-9_+-]{1,32}), and the editor completes ":name".
import type { MarkdownIt as MD } from "markdown-it";
import type { RenderEnv } from "./links";

/** ":name:" in text; group 1 is the name. */
const EMOJI_RE = /:([a-z0-9_+-]{1,32}):/g;

export interface EmojiMatch {
  /** Offset of the opening ":". */
  start: number;
  /** Offset after the closing ":". */
  end: number;
  name: string;
}

/** The ":name:" codes of known emojis in text (names not in known stay text). */
export function findEmojis(text: string, known: ReadonlyMap<string, string>): EmojiMatch[] {
  if (known.size === 0 || !text.includes(":")) return [];
  const out: EmojiMatch[] = [];
  EMOJI_RE.lastIndex = 0;
  for (let m = EMOJI_RE.exec(text); m; m = EMOJI_RE.exec(text)) {
    const name = m[1] ?? "";
    if (!known.has(name)) {
      // "a:b:c:" → the closing ":" of an unknown code may open a known one.
      EMOJI_RE.lastIndex = m.index + 1 + name.length;
      continue;
    }
    out.push({ start: m.index, end: m.index + m[0].length, name });
  }
  return out;
}

/**
 * markdown-it plugin: ":name:" of an emoji in env.emojis becomes
 * <img class="emoji" src alt=":name:" title=":name:">. Text inside links
 * (and code, which is no text token) is left alone.
 */
export function customEmojis(md: MD) {
  const esc = md.utils.escapeHtml;
  md.renderer.rules.custom_emoji = (tokens, idx) => {
    const t = tokens[idx];
    const code = esc(`:${t?.content ?? ""}:`);
    const src = esc(String(t?.attrGet("src") ?? ""));
    return `<img class="emoji" src="${src}" alt="${code}" title="${code}">`;
  };
  md.core.ruler.push("custom_emojis", (state) => {
    const known = (state.env?.bedocu as RenderEnv | undefined)?.emojis;
    if (!known || known.size === 0) return;
    for (const block of state.tokens) {
      if (block.type !== "inline" || !block.children || !block.content.includes(":")) continue;
      const out: typeof block.children = [];
      let inLink = 0;
      for (const t of block.children) {
        if (t.type === "link_open") inLink++;
        else if (t.type === "link_close") inLink--;
        const found = t.type === "text" && inLink === 0 ? findEmojis(t.content, known) : [];
        if (found.length === 0) {
          out.push(t);
          continue;
        }
        let pos = 0;
        for (const m of found) {
          if (m.start > pos) {
            const text = new state.Token("text", "", 0);
            text.content = t.content.slice(pos, m.start);
            out.push(text);
          }
          const img = new state.Token("custom_emoji", "img", 0);
          img.content = m.name;
          img.attrSet("src", known.get(m.name) ?? "");
          out.push(img);
          pos = m.end;
        }
        if (pos < t.content.length) {
          const text = new state.Token("text", "", 0);
          text.content = t.content.slice(pos);
          out.push(text);
        }
      }
      block.children = out;
    }
  });
}

/**
 * The ":query" the caret is in (text = the line up to the caret), or null.
 * Needs at least one name character after ":", and no word character right
 * before it (so "12:30" and "http://x" don't trigger). start is the offset
 * of the ":".
 */
export function emojiQueryAt(text: string): { start: number; query: string } | null {
  const m = /(?:^|[^\p{L}\p{N}_:])(:([a-z0-9_+-]{1,32}))$/u.exec(text);
  if (!m) return null;
  const query = m[2] ?? "";
  return { start: text.length - query.length - 1, query };
}

export interface EmojiSuggestion {
  name: string;
  label: string;
  insertText: string;
  url: string;
}

/** Emojis whose name contains query, names starting with it first (then by name). */
export function emojiSuggestions(
  emojis: readonly { name: string; url: string }[],
  query: string,
  limit = 50,
): EmojiSuggestion[] {
  const q = query.toLowerCase();
  return emojis
    .filter((e) => e.name.includes(q))
    .sort((a, b) => {
      const pa = a.name.startsWith(q) ? 0 : 1;
      const pb = b.name.startsWith(q) ? 0 : 1;
      return pa - pb || a.name.localeCompare(b.name);
    })
    .slice(0, limit)
    .map((e) => ({ name: e.name, label: `:${e.name}:`, insertText: `:${e.name}: `, url: e.url }));
}
