// Markdown → HTML for the live preview. Raw HTML is disabled (markdown-it
// escapes it); the caller still sanitizes the result with DOMPurify.
import markdownit, { type Env, type MarkdownIt as MD } from "markdown-it";
import { embeds } from "@/features/embeds/markdown";
import { findTags } from "@/features/tags/parse";
import { customEmojis } from "./emoji";
import { DIAGRAM_LANGS, isStep, MERMAID, parseFenceInfo, SHELL_LANGS, shellLabel } from "./fences";
import { noteHref, type RenderEnv, resolveAttachmentUrl } from "./links";
import { findMentions } from "./mentions";

export type { RenderEnv };

/** Our render context travels in markdown-it's env under this key. */
function renderEnv(env: Env | undefined): RenderEnv | undefined {
  return env?.bedocu as RenderEnv | undefined;
}

/** Renders src for a document located at env (project + dir). */
export function renderMarkdown(md: MD, src: string, env: RenderEnv): string {
  return md.render(src, { bedocu: env });
}

/** Highlights a fenced block; null = render it as plain escaped code. */
export type Highlight = (code: string, info: string) => string | null;

/**
 * GitHub-style task lists: "- [ ] todo" / "- [x] done" become disabled
 * checkboxes. Each carries its source line (0-based) as data-task-line, so
 * the read view can enable them and toggle that line (features/documents/tasks.ts).
 */
function taskLists(md: MD) {
  md.core.ruler.after("inline", "task_lists", (state) => {
    const tokens = state.tokens;
    for (let i = 2; i < tokens.length; i++) {
      const inline = tokens[i];
      if (
        inline?.type !== "inline" ||
        tokens[i - 1]?.type !== "paragraph_open" ||
        tokens[i - 2]?.type !== "list_item_open"
      ) {
        continue;
      }
      const first = inline.children?.[0];
      const m = first?.type === "text" ? /^\[([ xX])\] /.exec(first.content) : null;
      if (!first || !m) continue;
      first.content = first.content.slice(m[0].length);
      const box = new state.Token("html_inline", "", 0);
      const line = inline.map?.[0] ?? tokens[i - 2]?.map?.[0];
      const lineAttr = line !== undefined ? ` data-task-line="${line}"` : "";
      box.content = `<input type="checkbox" class="task-list-item-checkbox"${lineAttr} disabled${m[1] === " " ? "" : " checked"}> `;
      inline.children?.unshift(box);
      tokens[i - 2]?.attrJoin("class", "task-list-item");
    }
  });
}

function rewriteUrls(md: MD) {
  const defaultImage = md.renderer.rules.image;
  md.renderer.rules.image = (tokens, idx, opts, env, self) => {
    const t = tokens[idx];
    const src = t?.attrGet("src")?.toString();
    if (t && src) t.attrSet("src", resolveAttachmentUrl(src, renderEnv(env)));
    t?.attrSet("loading", "lazy");
    return defaultImage
      ? defaultImage(tokens, idx, opts, env, self)
      : self.renderToken(tokens, idx, opts);
  };
  const defaultLink = md.renderer.rules.link_open;
  md.renderer.rules.link_open = (tokens, idx, opts, env, self) => {
    const t = tokens[idx];
    const href = t?.attrGet("href")?.toString();
    const re = renderEnv(env);
    // A link to another note's file: in-app on the app, inert on the public
    // page (an attachment that happens to end in .md is resolved as one).
    const note = t && href && NOTE_LINK_RE.test(href) && !href.includes("_attachments/");
    const to = note && re?.noteDir !== undefined ? noteHref(re.noteDir, href) : null;
    if (t && to) {
      t.attrSet("href", to);
      t.attrJoin("class", "note-link");
    } else if (t && note && re?.attachmentBase) {
      t.attrs = (t.attrs ?? []).filter(([k]) => k !== "href");
    } else if (t && href) {
      const resolved = resolveAttachmentUrl(href, re);
      t.attrSet("href", resolved);
      if (/^https?:\/\//i.test(resolved)) {
        t.attrSet("target", "_blank");
        t.attrSet("rel", "noopener noreferrer");
      }
    }
    return defaultLink
      ? defaultLink(tokens, idx, opts, env, self)
      : self.renderToken(tokens, idx, opts);
  };
}

/** A relative link to a .md file (maybe another note). */
const NOTE_LINK_RE = /^(?![a-z][a-z0-9+.-]*:|[/#?])[^?#]*\.md(?:[?#]|$)/i;

/**
 * "@name" of a known user (env.mentions) becomes a mention chip:
 * <span class="mention">@name</span>, plus "mention-me" for my own name.
 * Text inside links (and code, which is no text token) is left alone.
 */
function mentions(md: MD) {
  md.core.ruler.push("mentions", (state) => {
    const re = renderEnv(state.env);
    const known = re?.mentions;
    if (!known || known.size === 0) return;
    for (const block of state.tokens) {
      if (block.type !== "inline" || !block.children || !block.content.includes("@")) continue;
      const out: typeof block.children = [];
      let inLink = 0;
      for (const t of block.children) {
        if (t.type === "link_open") inLink++;
        else if (t.type === "link_close") inLink--;
        const found = t.type === "text" && inLink === 0 ? findMentions(t.content, known) : [];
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
          const open = new state.Token("mention_open", "span", 1);
          open.attrSet("class", m.name.toLowerCase() === re.me ? "mention mention-me" : "mention");
          const text = new state.Token("text", "", 0);
          text.content = `@${m.name}`;
          out.push(open, text, new state.Token("mention_close", "span", -1));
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
 * "#tag" becomes a chip: <button type="button" class="tag" data-tag="linux">#Linux</button>
 * (the Preview opens the sidebar's Tags panel on a click). Same rules as
 * the server (features/tags/parse.ts). Text inside links (and code, which is
 * no text token) is left alone, and so is the public share page (no noteDir),
 * where tags stay plain text.
 */
function tags(md: MD) {
  md.core.ruler.push("tags", (state) => {
    if (renderEnv(state.env)?.noteDir === undefined) return;
    for (const block of state.tokens) {
      if (block.type !== "inline" || !block.children || !block.content.includes("#")) continue;
      const out: typeof block.children = [];
      let inLink = 0;
      for (const t of block.children) {
        if (t.type === "link_open") inLink++;
        else if (t.type === "link_close") inLink--;
        const found = t.type === "text" && inLink === 0 ? findTags(t.content) : [];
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
          const open = new state.Token("tag_open", "button", 1);
          open.attrSet("type", "button");
          open.attrSet("class", "tag");
          open.attrSet("data-tag", m.tag);
          open.attrSet("title", `Show notes tagged #${m.tag}`);
          const text = new state.Token("text", "", 0);
          text.content = t.content.slice(m.start, m.end);
          out.push(open, text, new state.Token("tag_close", "button", -1));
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
 * data-line="<first source line>" on every block that opens (headings,
 * paragraphs, list items, quotes, tables, rows, code blocks, rules), for the
 * editor's line-anchored synced scroll (see scroll-sync.ts). Highlighted
 * fences render their own <pre> and get none; the scroll interpolates there.
 */
function sourceLines(md: MD) {
  md.core.ruler.push("source_lines", (state) => {
    for (const t of state.tokens) {
      if (t.map && t.block && t.nesting >= 0) t.attrSet("data-line", String(t.map[0]));
    }
  });
}

/**
 * Code figures by note type. In install notes every shell fence becomes a
 * step: <figure class="code-figure code-step"> with a header (Step N, an
 * "OS · shell" label, a Copy button) around the usual code block. In diagram
 * notes, diagram-language fences get a "Diagram · <lang>" header instead.
 * Mermaid fences become such a figure in every note type, with a Source
 * toggle: the Preview renders them to SVG (diagrams.ts) and keeps the code
 * as the fallback. Other fences render as before. The figure takes over
 * the fence's data-line (synced scroll); the Preview handles the clicks.
 */
function codeFigures(md: MD) {
  const fence = md.renderer.rules.fence;
  if (!fence) return;
  const esc = md.utils.escapeHtml;
  md.renderer.rules.fence = (tokens, idx, opts, env, self) => {
    const t = tokens[idx];
    const type = renderEnv(env)?.docType;
    if (!t || !env) return fence(tokens, idx, opts, env, self);
    const info = parseFenceInfo(t.info);
    let cls: string;
    let head: string;
    if (info.lang === MERMAID) {
      cls = "code-figure code-diagram";
      head =
        '<span class="code-figure-label">Diagram · mermaid</span>' +
        '<button type="button" class="diagram-source" aria-pressed="false">Source</button>';
    } else if (type === "install" && SHELL_LANGS.has(info.lang)) {
      let step = "";
      if (isStep(info)) {
        const n = ((env.bedocuStep as number | undefined) ?? 0) + 1;
        env.bedocuStep = n;
        step = `<span class="code-step-num">Step ${n}</span>`;
      }
      cls = "code-figure code-step";
      head = `${step}<span class="code-figure-label">${esc(shellLabel(info))}</span>`;
    } else if (type === "diagram" && DIAGRAM_LANGS.has(info.lang)) {
      cls = "code-figure code-diagram";
      head =
        `<span class="code-figure-label">Diagram · ${esc(info.lang)}</span>` +
        '<span class="code-figure-note">Preview rendering comes in a later version</span>';
    } else {
      return fence(tokens, idx, opts, env, self);
    }
    const line = t.attrGet("data-line");
    if (line !== null) t.attrs = t.attrs?.filter(([k]) => k !== "data-line") ?? null;
    const lineAttr = line !== null ? ` data-line="${esc(String(line))}"` : "";
    return (
      `<figure class="${cls}"${lineAttr} data-lang="${esc(info.lang)}">` +
      `<figcaption class="code-figure-head">${head}` +
      '<button type="button" class="code-copy">Copy</button></figcaption>' +
      `${fence(tokens, idx, opts, env, self)}</figure>\n`
    );
  };
}

export interface MarkdownOptions {
  /** Mark blocks with their source line (editor preview with synced scroll). */
  sourceLines?: boolean;
}

/** A markdown-it instance with raw HTML off, linkify, task lists and attachment links. */
export function createMarkdown(highlight?: Highlight, opts: MarkdownOptions = {}): MD {
  const md = markdownit({
    html: false,
    linkify: true,
    typographer: false,
    highlight: highlight ? (code, lang) => highlight(code, lang) ?? "" : undefined,
  });
  md.use(taskLists)
    .use(rewriteUrls)
    .use(mentions)
    .use(tags)
    .use(customEmojis)
    .use(codeFigures)
    .use(embeds);
  if (opts.sourceLines) md.use(sourceLines);
  return md;
}
