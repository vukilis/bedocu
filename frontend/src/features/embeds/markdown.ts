// Embeds in rendered Markdown: a provider's address alone in a paragraph, or
//
//   ```embed height=600 title="Team roadmap"
//   https://www.figma.com/design/...
//   ```
//
// (options may also follow the address, one key=value per line). What is
// rendered is an inert card: the address, a Load button and a link. The
// frame itself is only ever made by EmbedHost (host.ts), which matches the
// address again, so no note content can produce one.
import type { MarkdownIt as MD } from "markdown-it";
import type { RenderEnv } from "@/features/editor/links";
import { matchEmbed } from "./providers";

/** Frame heights a note may ask for (px). */
export const MIN_HEIGHT = 160;
export const MAX_HEIGHT = 1600;
const MAX_TITLE = 120;
/** Longest address shown on a card (a diagrams.net one holds the diagram). */
const MAX_SHOWN = 200;

export type EmbedFence = {
  /** The first line that isn't empty, without the <> of an autolink. */
  url: string;
  title: string;
  /** Clamped px; 0 = the provider's default. */
  height: number;
};

/** A height option ("600", "600px") clamped to what a frame may have; 0 when it is none. */
export function embedHeight(v: string | undefined): number {
  const n = Number(/^(\d{1,6})(?:px)?$/i.exec(v ?? "")?.[1] ?? 0);
  return n > 0 ? Math.min(Math.max(n, MIN_HEIGHT), MAX_HEIGHT) : 0;
}

/** Reads an ```embed fence: its info string and its content. */
export function parseEmbedFence(info: string, content: string): EmbedFence {
  const opts: Record<"height" | "title", string> = { height: "", title: "" };
  const set = (key: string, value: string) => {
    const k = key.toLowerCase();
    if (k === "height" || k === "title") opts[k] = value;
  };
  for (const m of info.matchAll(/([a-z]+)=(?:"([^"]*)"|(\S*))/gi)) {
    set(m[1] ?? "", m[2] ?? m[3] ?? "");
  }
  const lines = content.split("\n").map((l) => l.trim());
  const at = lines.findIndex((l) => l !== "");
  for (const line of lines.slice(at + 1)) {
    const m = /^([a-z]+)\s*=\s*(?:"([^"]*)"|(.*))$/i.exec(line);
    if (m) set(m[1] ?? "", m[2] ?? m[3] ?? "");
  }
  return {
    url: (lines[at] ?? "").replace(/^<(.*)>$/, "$1"),
    title: opts.title.replace(/\s+/g, " ").trim().slice(0, MAX_TITLE),
    height: embedHeight(opts.height),
  };
}

/** The address of a paragraph that holds nothing else (bare or as <autolink>), "" otherwise. */
function loneAddress(paragraph: string): string {
  const s = paragraph.trim();
  return /^(?:https:\/\/[^\s<>]+|<https:\/\/[^\s<>]+>)$/i.test(s) ? s.replace(/^<|>$/g, "") : "";
}

/**
 * Turns lone provider addresses and ```embed fences into "embed" tokens. An
 * address of a provider that is off (or of none) stays the link it is, also
 * from a fence; without env.embeds (exports) everything does. The items of a
 * tight list hold no paragraphs, so addresses there stay links too.
 */
export function embeds(md: MD) {
  const esc = md.utils.escapeHtml;
  const attr = (name: string, v: string | number | null) =>
    v === null || v === "" || v === 0 ? "" : ` ${name}="${esc(String(v))}"`;

  md.core.ruler.push("embeds", (state) => {
    const enabled = (state.env?.bedocu as RenderEnv | undefined)?.embeds;
    const out: typeof state.tokens = [];
    const tokens = state.tokens;
    for (let i = 0; i < tokens.length; i++) {
      const t = tokens[i];
      if (!t) continue;
      let fence: EmbedFence | null = null;
      let skip = 0;
      if (t.type === "fence" && /^embed(?:\s|$)/i.test(t.info.trim())) {
        fence = parseEmbedFence(t.info, t.content);
      } else if (enabled && t.type === "paragraph_open" && !t.hidden) {
        const url = loneAddress(tokens[i + 1]?.content ?? "");
        const match = url ? matchEmbed(url) : null;
        if (match && enabled.includes(match.id)) {
          fence = { url, title: "", height: 0 };
          skip = 2; // the inline token and paragraph_close
        }
      }
      if (!fence) {
        out.push(t);
        continue;
      }
      const token = new state.Token("embed", "", 0);
      token.block = true;
      token.map = t.map;
      token.content = t.content;
      token.meta = fence;
      out.push(token);
      i += skip;
    }
    state.tokens = out;
  });

  md.renderer.rules.embed = (tokens, idx, _opts, env) => {
    const t = tokens[idx];
    if (!t) return "";
    const { url, title, height } = t.meta as EmbedFence;
    const enabled = (env?.bedocu as RenderEnv | undefined)?.embeds;
    const line = attr("data-line", t.attrGet("data-line")?.toString() ?? null);
    const shown = title || (url.length > MAX_SHOWN ? `${url.slice(0, MAX_SHOWN)}…` : url);
    const hint = (s: string) => (enabled ? ` <span class="embed-hint">${esc(s)}</span>` : "");
    if (!/^https?:\/\/[^\s<>]+$/i.test(url)) {
      // No address: the block stays what it is, code.
      return `<pre${line}><code>${esc(t.content)}</code></pre>\n<p>${hint("An embed needs a web address (https://…) on its first line.")}</p>\n`;
    }
    const link = `href="${esc(md.normalizeLink(url))}" target="_blank" rel="noopener noreferrer"`;
    const match = matchEmbed(url);
    if (!match || !enabled?.includes(match.id)) {
      return `<p${line}><a ${link}>${esc(shown)}</a>${match ? "" : hint("This address can't be embedded.")}</p>\n`;
    }
    return (
      `<figure class="embed" tabindex="-1"${line}${attr("data-embed", url)}${attr("data-height", height)}>` +
      '<figcaption class="embed-head">' +
      `<span class="embed-text"><span class="embed-label">${esc(match.label)}</span>` +
      `<span class="embed-title">${esc(shown)}</span></span>` +
      `<span class="embed-actions"><button type="button" class="embed-load" aria-label="${esc(`Load ${match.label}: ${shown}`)}">Load</button>` +
      `<a class="embed-open" ${link}>Open in new tab</a></span>` +
      "</figcaption></figure>\n"
    );
  };
}
