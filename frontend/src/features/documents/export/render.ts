// The rendered note for HTML export and Print: the read view's pipeline
// (markdown-it with raw HTML off → DOMPurify), light syntax highlighting,
// mermaid diagrams drawn to SVG, and nothing interactive left over.
import DOMPurify from "dompurify";
import type { HighlighterCore } from "shiki/core";
import { applyHeadingIds } from "@/features/documents/toc";
import { DIAGRAM_SELECTOR, fenceSource, sourceHash } from "@/features/editor/diagrams";
import { getHighlighter, resolveLang } from "@/features/editor/highlight";
import { createMarkdown, renderMarkdown } from "@/features/editor/markdown";
import type { DocType } from "@/lib/api/types";
import { EXPORT_CSS } from "./style";

/** What an export needs of a note (the editor passes its unsaved draft). */
export interface ExportNote {
  title: string;
  slug: string;
  content: string;
  type: DocType;
  projectId: number | null;
  /** Dir relative to the project ([<collection>/][<folder>]): resolves attachment links. */
  dir: string;
  /** Dir under notes/ ("<project-slug>/<dir>"): note links become app links. */
  noteDir?: string;
  mentions?: ReadonlySet<string>;
  me?: string;
  emojis?: ReadonlyMap<string, string>;
}

const THEME = "github-light";
const FONT = 'system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif';

function escapeHtml(s: string): string {
  return s.replace(
    /[&<>"']/g,
    (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] ?? c,
  );
}

async function drawDiagrams(root: HTMLElement) {
  const figures = root.querySelectorAll<HTMLElement>(DIAGRAM_SELECTOR);
  if (figures.length === 0) return;
  let pele: typeof import("pele/lazy");
  try {
    pele = await import("pele/lazy");
  } catch {
    return; // the source stays
  }
  for (const fig of figures) {
    const code = fig.querySelector(":scope > pre")?.textContent;
    if (code == null) continue;
    const source = fenceSource(code);
    try {
      await pele.load(pele.detectType(source));
      const { svg } = pele.render(source, {
        fontFamily: FONT,
        fontSize: 15,
        idPrefix: `pele-${sourceHash(source)}-`,
        responsive: true,
      });
      const box = root.ownerDocument.createElement("div");
      box.className = "diagram-svg";
      box.innerHTML = DOMPurify.sanitize(svg, { USE_PROFILES: { svg: true, svgFilters: true } });
      fig.querySelector(":scope > figcaption")?.after(box);
      fig.classList.add("diagram-rendered");
    } catch {
      // keep the source
    }
  }
}

/** Reads a same-origin URL (with the session cookie) as a data: URL, or null. */
async function dataUrl(url: string): Promise<string | null> {
  try {
    const res = await fetch(url, { credentials: "same-origin" });
    if (!res.ok) return null;
    const blob = await res.blob();
    return await new Promise((resolve) => {
      const r = new FileReader();
      r.onload = () => resolve(typeof r.result === "string" ? r.result : null);
      r.onerror = () => resolve(null);
      r.readAsDataURL(blob);
    });
  } catch {
    return null;
  }
}

/**
 * The note's body as sanitized HTML. Relative URLs become absolute (the file
 * is opened elsewhere); with inlineImages, same-origin images are embedded as
 * data: URLs (external ones stay links: the app's CSP allows no fetch there).
 */
export async function renderNoteBody(note: ExportNote, inlineImages: boolean): Promise<string> {
  let h: HighlighterCore | null = null;
  const md = createMarkdown((code, info) => {
    const lang = resolveLang(info);
    if (!h || !lang) return null;
    try {
      return h.codeToHtml(code, { lang, theme: THEME });
    } catch {
      return null;
    }
  });
  const langs = new Set<string>();
  for (const t of md.parse(note.content, {})) {
    const lang = t.type === "fence" ? resolveLang(t.info) : null;
    if (lang) langs.add(lang);
  }
  try {
    h = await getHighlighter(THEME, [...langs]);
  } catch {
    h = null; // plain code blocks
  }
  const html = DOMPurify.sanitize(
    renderMarkdown(md, note.content, {
      projectId: note.projectId,
      dir: note.dir,
      noteDir: note.noteDir,
      mentions: note.mentions,
      me: note.me,
      docType: note.type,
      emojis: note.emojis,
    }),
    { ADD_ATTR: ["target"] },
  );

  // An inert document: nothing loads while it is worked on.
  const doc = new DOMParser().parseFromString("<!DOCTYPE html><body></body>", "text/html");
  const root = doc.body;
  root.innerHTML = html;
  applyHeadingIds(root);
  await drawDiagrams(root);

  for (const b of root.querySelectorAll("button.code-copy, button.diagram-source")) b.remove();
  for (const b of root.querySelectorAll<HTMLElement>("button.tag")) {
    const span = doc.createElement("span");
    span.className = "tag";
    span.textContent = b.textContent;
    b.replaceWith(span);
  }
  const origin = window.location.origin;
  for (const a of root.querySelectorAll("a[href]")) {
    const href = a.getAttribute("href") ?? "";
    if (href.startsWith("/")) a.setAttribute("href", new URL(href, origin).href);
  }
  const images = [...root.querySelectorAll("img[src]")];
  await Promise.all(
    images.map(async (img) => {
      img.removeAttribute("loading");
      const src = img.getAttribute("src") ?? "";
      if (!src.startsWith("/") || src.startsWith("//")) return;
      const abs = new URL(src, origin).href;
      img.setAttribute("src", (inlineImages && (await dataUrl(abs))) || abs);
    }),
  );
  return root.innerHTML;
}

/** The note title as the export's heading and the page's main element. */
export function exportMain(note: ExportNote, body: string): string {
  return `<h1 class="bx-title">${escapeHtml(note.title || "Untitled")}</h1>\n${body}`;
}

/** One self-contained HTML file: inlined CSS, images as data: URLs, no scripts. */
export async function renderHtmlFile(note: ExportNote): Promise<string> {
  const body = await renderNoteBody(note, true);
  const title = escapeHtml(note.title || "Untitled");
  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data: https:; style-src 'unsafe-inline'">
<meta name="generator" content="bedocu">
<title>${title}</title>
<style>body{margin:0;background:#fff}${EXPORT_CSS}</style>
</head>
<body>
<main class="bx">
${exportMain(note, body)}
</main>
</body>
</html>
`;
}
