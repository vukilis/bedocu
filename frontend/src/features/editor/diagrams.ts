// Mermaid fences → SVG with pele, loaded on demand. The markdown renderer
// (codeFigures in markdown.ts) turns every mermaid fence into a figure with
// the source as the fallback; renderDiagrams then adds the sanitized SVG to
// each figure already in the DOM. pele is only ever imported dynamically, so
// notes without a mermaid fence never download it.
import DOMPurify from "dompurify";
import { MERMAID } from "./fences";

type Pele = typeof import("pele/lazy");

/** The diagram figures renderDiagrams works on. */
export const DIAGRAM_SELECTOR = `figure.code-diagram[data-lang="${MERMAID}"]`;

/**
 * Whether rendered (escaped) HTML has a mermaid figure. Text can't fake it:
 * markdown-it escapes quotes in content and attribute values.
 */
export function hasDiagrams(html: string): boolean {
  return html.includes(`data-lang="${MERMAID}"`);
}

/** The text of a fence's code block, without the newline markdown-it keeps at the end. */
export function fenceSource(code: string): string {
  return code.replace(/\n+$/, "");
}

/**
 * Cache key of a rendered diagram: its source and the font it was laid out
 * with. Colours are not part of it: pele draws with CSS variables, which
 * preview.css maps to the theme, so a theme switch needs no re-render.
 */
export function diagramKey(source: string, font: string): string {
  return `${font}\u0000${source}`;
}

/** FNV-1a of s in base 36: a short, stable id prefix per diagram source. */
export function sourceHash(s: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return (h >>> 0).toString(36);
}

const MAX_ERROR = 200;

/**
 * The one-line error shown under a source that did not render. pele's
 * syntax errors span several lines (message, snippet, caret, expectation):
 * the first and the last are kept.
 */
export function errorLine(err: unknown): string {
  const raw = err instanceof Error ? err.message : String(err);
  const lines = raw
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l !== "" && !/^-*\^$/.test(l));
  let msg = lines[0] ?? "Unknown error";
  const last = lines[lines.length - 1];
  if (lines.length > 1 && last && last !== msg) msg = `${msg.replace(/:$/, "")}: ${last}`;
  msg = `Diagram error: ${msg}`;
  return msg.length > MAX_ERROR ? `${msg.slice(0, MAX_ERROR - 1)}…` : msg;
}

export type DiagramResult = { svg: string } | { error: string };

/** A small LRU of rendered diagrams (sanitized SVG or the error line). */
export class DiagramCache {
  private readonly map = new Map<string, DiagramResult>();
  private readonly max: number;
  constructor(max = 64) {
    this.max = max;
  }

  get(key: string): DiagramResult | undefined {
    const v = this.map.get(key);
    if (v !== undefined) {
      this.map.delete(key);
      this.map.set(key, v);
    }
    return v;
  }

  set(key: string, value: DiagramResult): void {
    this.map.delete(key);
    this.map.set(key, value);
    if (this.map.size > this.max) {
      const oldest = this.map.keys().next().value;
      if (oldest !== undefined) this.map.delete(oldest);
    }
  }

  get size(): number {
    return this.map.size;
  }
}

const cache = new DiagramCache();
let pele: Pele | null = null;
let loading: Promise<Pele> | null = null;

function loadPele(): Promise<Pele> {
  loading ??= import("pele/lazy").then(
    (m) => {
      pele = m;
      return m;
    },
    (err: unknown) => {
      loading = null; // try again on the next render
      throw err;
    },
  );
  return loading;
}

interface Layout {
  fontFamily: string;
  fontSize: number;
}

function layoutOf(root: HTMLElement): Layout {
  const cs = getComputedStyle(root);
  return {
    fontFamily: cs.fontFamily || "sans-serif",
    fontSize: Number.parseFloat(cs.fontSize) || 16,
  };
}

function sanitize(svg: string): string {
  return DOMPurify.sanitize(svg, { USE_PROFILES: { svg: true, svgFilters: true } });
}

function draw(p: Pele, source: string, layout: Layout): DiagramResult {
  try {
    const { svg } = p.render(source, {
      fontFamily: layout.fontFamily,
      fontSize: layout.fontSize,
      idPrefix: `pele-${sourceHash(source)}-`,
      responsive: true,
    });
    return { svg: sanitize(svg) };
  } catch (err) {
    return { error: errorLine(err) };
  }
}

/** Shows a result in its figure: the SVG above the (now hidden) source, or an error line under it. */
function apply(fig: HTMLElement, result: DiagramResult) {
  for (const old of fig.querySelectorAll(":scope > .diagram-svg, :scope > .diagram-error")) {
    old.remove();
  }
  if ("svg" in result) {
    const box = document.createElement("div");
    box.className = "diagram-svg";
    box.innerHTML = result.svg; // sanitized with DOMPurify's SVG profile
    fig.querySelector(":scope > figcaption")?.after(box);
    fig.classList.add("diagram-rendered");
  } else {
    const p = document.createElement("p");
    p.className = "diagram-error";
    p.textContent = result.error;
    fig.append(p);
    fig.classList.remove("diagram-rendered", "diagram-show-source");
  }
}

/**
 * Renders the mermaid figures under root. Cached diagrams (and every
 * diagram once pele and its diagram type are loaded) are drawn right away,
 * so a re-render while typing doesn't flash the source; the rest after
 * pele loads. Figures that left the DOM meanwhile are skipped.
 */
export function renderDiagrams(root: HTMLElement): void {
  const figures = root.querySelectorAll<HTMLElement>(DIAGRAM_SELECTOR);
  if (figures.length === 0) return;
  const layout = layoutOf(root);
  const font = `${layout.fontSize}px ${layout.fontFamily}`;
  for (const fig of figures) {
    const code = fig.querySelector(":scope > pre")?.textContent;
    if (code == null) continue;
    const source = fenceSource(code);
    const key = diagramKey(source, font);
    const hit = cache.get(key);
    if (hit) {
      apply(fig, hit);
      continue;
    }
    let type: ReturnType<Pele["detectType"]> = null;
    try {
      type = pele?.detectType(source) ?? null;
    } catch {}
    if (pele && (type === null || pele.registered(type))) {
      const result = draw(pele, source, layout);
      cache.set(key, result);
      apply(fig, result);
      continue;
    }
    loadPele()
      .then(async (p) => {
        let loaded = true;
        try {
          await p.load(p.detectType(source));
        } catch (err) {
          // A syntax error is render()'s to report; a chunk that failed to
          // load is not cached, so the next render tries again.
          loaded = !(err instanceof Error && err.name !== "PeleError");
        }
        const result = draw(p, source, layout);
        if (loaded) cache.set(key, result);
        if (fig.isConnected) apply(fig, result);
      })
      .catch(() => {
        if (fig.isConnected) apply(fig, { error: "Diagram error: the renderer failed to load" });
      });
  }
}

/** Source toggle of a rendered diagram (delegated click in the Preview; no inline handler: CSP). */
export function toggleDiagramSource(button: HTMLButtonElement): void {
  const fig = button.closest("figure");
  if (!fig) return;
  const on = fig.classList.toggle("diagram-show-source");
  button.setAttribute("aria-pressed", String(on));
}
