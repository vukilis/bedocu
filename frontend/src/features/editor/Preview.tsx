// Live Markdown preview: markdown-it (raw HTML off) → DOMPurify, with shiki
// code highlighting loaded on demand. Default export for React.lazy.
import { useRouter } from "@tanstack/react-router";
import DOMPurify from "dompurify";
import { type RefObject, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { HighlighterCore } from "shiki/core";
import { NOTE_FONT_CLASS, NOTE_WIDTH_CLASS } from "@/features/documents/reading";
import { applyHeadingIds } from "@/features/documents/toc";
import { EmbedHost, type EmbedSettings, setContent } from "@/features/embeds/host";
import { openTag } from "@/features/tags/store";
import type { DocType, NoteFont, NoteWidth } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { hasDiagrams, renderDiagrams, toggleDiagramSource } from "./diagrams";
import { copyText } from "./fences";
import { getHighlighter, resolveLang, resolveTheme } from "./highlight";
import { createMarkdown, type RenderEnv, renderMarkdown } from "./markdown";
import {
  type Anchor,
  EDGE_PX,
  editorLineAt,
  previewScrollTop,
  type ScrollPos,
} from "./scroll-sync";
import "./preview.css";

/** The embed dialog takes the rules from here: imported there too, they would become a chunk of their own that the public page has to load. */
export { matchEmbed, PROVIDERS } from "@/features/embeds/providers";

const DEBOUNCE_MS = 150;
/** While a note is written, an embed's address has to stand still this long before autoload. */
const EMBED_SETTLE_MS = 1000;

export interface PreviewProps {
  source: string;
  projectId: number | null;
  /** The note's directory relative to the project ([<collection>/][<folder>]): resolves relative attachment links. */
  dir: string;
  syntaxTheme: string;
  /** px (note_text_size preference). */
  fontSize: number;
  /** note_font preference. */
  font?: NoteFont;
  /** note_width preference (read view only). */
  width?: NoteWidth;
  /**
   * Synced scroll: Preview puts a "scroll to the editor's position" function
   * here; the editor calls it on scroll (no React re-render per scroll event).
   * Blocks then carry data-line, and the scroll is line-anchored.
   */
  scrollRef?: RefObject<((pos: ScrollPos) => void) | null>;
  /** Synced scroll the other way: the source position at the preview's top when the user scrolls it. */
  onScrollSync?: (pos: ScrollPos) => void;
  className?: string;
  /** Debounce in ms before re-rendering after `source` changes; 0 renders right away (read view). */
  delay?: number;
  /** Serve attachments from this URL prefix instead of the project API (public share page). */
  attachmentBase?: string;
  /** The note's directory under notes/ ("<project-slug>/<dir>"): links to other notes work in-app. */
  noteDir?: string;
  /** Lower-case usernames shown as mention chips. */
  mentions?: ReadonlySet<string>;
  /** Mention chips are focusable buttons: the caller shows a user card for them (useUserCard). */
  mentionCards?: boolean;
  /** My username (lower case), highlighted when mentioned. */
  me?: string;
  /** The note's type (install: numbered shell steps; diagram: labelled diagram sources). */
  docType?: DocType;
  /** Custom emojis (name → image URL): ":name:" renders as the image. */
  emojis?: ReadonlyMap<string, string>;
  /**
   * Clickable task checkboxes (read view, write access): called with the
   * task's source line (0-based) on a click; false reverts the click. Unset =
   * checkboxes stay disabled (editor preview, public page).
   */
  onTaskToggle?: (line: number) => boolean;
  /** Task checkboxes are disabled while true (a toggle is being saved). */
  tasksBusy?: boolean;
  /** Embeds (useEmbeds); unset = their addresses stay links. */
  embeds?: EmbedSettings;
}

/** In-app links (notes) navigate inside the SPA instead of reloading the page. */
const IN_APP_LINK = /^\/(?:docs|d)\//;

interface HighlightState {
  h: HighlighterCore | null;
  theme: string;
  /** Grammars (or the theme) the last render needed but were not loaded. */
  missing: Set<string>;
}

/** Copy button of a code figure (no inline handler: CSP): copies its code, shows "Copied" briefly. */
function copyCode(button: HTMLButtonElement) {
  const fig = button.closest("figure");
  const code = fig?.querySelector("pre")?.textContent;
  if (!fig || code == null) return;
  navigator.clipboard.writeText(copyText(fig.dataset.lang ?? "", code)).then(
    () => {
      button.textContent = "Copied";
      window.setTimeout(() => {
        button.textContent = "Copy";
      }, 1500);
    },
    () => {
      button.textContent = "Copy failed";
      window.setTimeout(() => {
        button.textContent = "Copy";
      }, 1500);
    },
  );
}

export default function Preview({
  source,
  projectId,
  dir,
  syntaxTheme,
  fontSize,
  font = "sans",
  width = "normal",
  scrollRef,
  onScrollSync,
  className,
  delay = DEBOUNCE_MS,
  attachmentBase,
  noteDir,
  mentions,
  mentionCards = false,
  me,
  docType,
  emojis,
  onTaskToggle,
  tasksBusy = false,
  embeds,
}: PreviewProps) {
  const router = useRouter();
  const [html, setHtml] = useState("");
  const [loads, setLoads] = useState(0); // bumps when grammars arrive → re-render
  const ref = useRef<HTMLElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  // Block positions for the synced scroll; null = measure again on the next scroll.
  const anchors = useRef<Anchor[] | null>(null);
  const sourceLines = scrollRef !== undefined;
  // scrollTop the editor last set: its scroll event is not echoed back.
  const applied = useRef<number | null>(null);
  const sync = useRef({ onScrollSync, lineCount: 1 });
  sync.current.onScrollSync = onScrollSync;
  const taskToggle = useRef(onTaskToggle);
  taskToggle.current = onTaskToggle;
  const tasksOn = onTaskToggle !== undefined;
  const embedHost = useRef<EmbedHost | null>(null);
  const embedsOn = embeds?.enabled;
  const hl = useRef<HighlightState>({
    h: null,
    theme: resolveTheme(syntaxTheme),
    missing: new Set(),
  });
  hl.current.theme = resolveTheme(syntaxTheme);

  const md = useMemo(
    () =>
      createMarkdown(
        (code, info) => {
          const lang = resolveLang(info);
          if (!lang) return null;
          const s = hl.current;
          if (
            !s.h?.getLoadedLanguages().includes(lang) ||
            !s.h.getLoadedThemes().includes(s.theme)
          ) {
            s.missing.add(lang);
            return null;
          }
          return s.h.codeToHtml(code, { lang, theme: s.theme });
        },
        { sourceLines },
      ),
    [sourceLines],
  );

  // biome-ignore lint/correctness/useExhaustiveDependencies: loads only triggers a re-render with the newly loaded grammars
  useEffect(() => {
    const render = () => {
      const s = hl.current;
      s.missing.clear();
      const env: RenderEnv = {
        projectId,
        dir,
        attachmentBase,
        noteDir,
        mentions,
        me,
        docType,
        emojis,
        embeds: embedsOn,
      };
      setHtml(DOMPurify.sanitize(renderMarkdown(md, source, env), { ADD_ATTR: ["target"] }));
      if (s.missing.size > 0) {
        const theme = s.theme;
        getHighlighter(theme, [...s.missing]).then(
          (h) => {
            s.h = h;
            setLoads((n) => n + 1);
          },
          () => {}, // keep plain code blocks
        );
      }
    };
    if (delay <= 0) {
      render();
      return;
    }
    const t = window.setTimeout(render, delay);
    return () => window.clearTimeout(t);
  }, [
    md,
    source,
    projectId,
    dir,
    attachmentBase,
    noteDir,
    mentions,
    me,
    docType,
    emojis,
    embedsOn,
    syntaxTheme,
    loads,
    delay,
  ]);

  // The rendered note, before everything below that works on it. Not
  // dangerouslySetInnerHTML: loaded embeds must survive a re-render while the
  // user types (setContent keeps their frames).
  useLayoutEffect(() => {
    if (contentRef.current) setContent(contentRef.current, html);
  }, [html]);

  useLayoutEffect(() => {
    if (!contentRef.current) return;
    const host = new EmbedHost(contentRef.current);
    embedHost.current = host;
    return () => {
      embedHost.current = null;
      host.dispose();
    };
  }, []);

  // Cards that load by themselves: again after a re-render, or on scroll.
  // biome-ignore lint/correctness/useExhaustiveDependencies: html is the trigger (new cards)
  useLayoutEffect(() => {
    if (embeds) embedHost.current?.update(embeds, delay > 0 ? EMBED_SETTLE_MS : 0);
  }, [html, embeds, delay]);

  // Links to other notes navigate inside the SPA (a plain click; a
  // modified click opens a tab as usual). Links are focusable themselves, so
  // Enter fires the same click.
  useEffect(() => {
    const el = contentRef.current;
    if (!el) return;
    const onClick = (e: MouseEvent) => {
      const box = e.target instanceof HTMLInputElement ? e.target : null;
      if (box?.classList.contains("task-list-item-checkbox")) {
        const toggle = taskToggle.current;
        const line = Number(box.dataset.taskLine);
        if (!toggle || box.disabled || !Number.isInteger(line) || !toggle(line)) {
          e.preventDefault();
        }
        return;
      }
      // "#tag" chip: the sidebar shows the Tags panel, which opens /tags on that tag.
      const chip = e.target instanceof Element ? e.target.closest("button.tag") : null;
      if (chip instanceof HTMLButtonElement && chip.dataset.tag) {
        openTag(chip.dataset.tag);
        return;
      }
      const copy = e.target instanceof Element ? e.target.closest("button.code-copy") : null;
      if (copy instanceof HTMLButtonElement) {
        copyCode(copy);
        return;
      }
      const src = e.target instanceof Element ? e.target.closest("button.diagram-source") : null;
      if (src instanceof HTMLButtonElement) {
        toggleDiagramSource(src);
        return;
      }
      const load = e.target instanceof Element ? e.target.closest("button.embed-load") : null;
      const card = load?.closest<HTMLElement>("figure.embed");
      if (card) {
        embedHost.current?.load(card);
        return;
      }
      if (
        e.defaultPrevented ||
        e.button !== 0 ||
        e.metaKey ||
        e.ctrlKey ||
        e.shiftKey ||
        e.altKey
      ) {
        return;
      }
      const a = e.target instanceof Element ? e.target.closest("a") : null;
      const href = a?.getAttribute("href");
      if (!href || !IN_APP_LINK.test(href) || a?.target) return;
      e.preventDefault();
      router.history.push(href);
    };
    el.addEventListener("click", onClick);
    return () => el.removeEventListener("click", onClick);
  }, [router]);

  // Mermaid figures → SVG (pele loads only when there is one). Before paint,
  // so cached diagrams don't flash their source on each re-render.
  // Heading ids too, so #hash links and the table of contents work in every
  // preview (editor, version history, public share), not only the read view.
  // A new fontSize or font alone re-lays them out: the cache is keyed by source + font,
  // so the new one draws fresh SVGs (the style is applied before this runs).
  // biome-ignore lint/correctness/useExhaustiveDependencies: fontSize and font are triggers (read through getComputedStyle)
  useLayoutEffect(() => {
    const el = contentRef.current;
    if (!el) return;
    applyHeadingIds(el);
    if (hasDiagrams(html)) renderDiagrams(el);
  }, [html, fontSize, font]);

  // Task checkboxes render disabled; the read view of a writer enables them.
  // biome-ignore lint/correctness/useExhaustiveDependencies: html is the trigger (new checkboxes)
  useLayoutEffect(() => {
    const el = contentRef.current;
    if (!el || !tasksOn) return;
    for (const box of el.querySelectorAll<HTMLInputElement>("input.task-list-item-checkbox")) {
      box.disabled = tasksBusy || box.dataset.taskLine === undefined;
    }
  }, [html, tasksOn, tasksBusy]);

  // Mention chips with a user card are reachable by keyboard.
  // biome-ignore lint/correctness/useExhaustiveDependencies: html is the trigger (new chips)
  useLayoutEffect(() => {
    const el = contentRef.current;
    if (!el || !mentionCards) return;
    for (const chip of el.querySelectorAll<HTMLElement>(".mention")) {
      chip.tabIndex = 0;
      chip.setAttribute("role", "button");
    }
  }, [html, mentionCards]);

  // New HTML, or a block changed size (an image loaded, the pane resized):
  // the measured block positions are stale.
  // biome-ignore lint/correctness/useExhaustiveDependencies: html is the trigger
  useEffect(() => {
    anchors.current = null;
  }, [html]);
  useEffect(() => {
    const el = contentRef.current;
    if (!sourceLines || !el) return;
    const ro = new ResizeObserver(() => {
      anchors.current = null;
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [sourceLines]);

  // Source lines of the rendered HTML (the anchors were measured from it).
  // biome-ignore lint/correctness/useExhaustiveDependencies: html is the trigger
  useEffect(() => {
    let n = 1;
    for (let i = source.indexOf("\n"); i !== -1; i = source.indexOf("\n", i + 1)) n++;
    sync.current.lineCount = n;
  }, [html]);

  const measure = (content: HTMLElement): Anchor[] => {
    if (!anchors.current) {
      const base = content.getBoundingClientRect().top;
      anchors.current = Array.from(content.querySelectorAll<HTMLElement>("[data-line]"), (b) => ({
        line: Number(b.dataset.line),
        top: b.getBoundingClientRect().top - base,
      })).sort((a, b) => a.line - b.line);
    }
    return anchors.current;
  };

  const onScroll = () => {
    const el = ref.current;
    const content = contentRef.current;
    const fn = sync.current.onScrollSync;
    if (!el || !content || !fn) return;
    const top = el.scrollTop;
    if (applied.current !== null && Math.abs(top - applied.current) < 1) {
      applied.current = null;
      return;
    }
    applied.current = null;
    const max = el.scrollHeight - el.clientHeight;
    let ratio = max > 0 ? top / max : 0;
    if (top <= EDGE_PX) ratio = 0;
    else if (top >= max - EDGE_PX) ratio = 1;
    const lineCount = sync.current.lineCount;
    const line = editorLineAt(measure(content), top, content.offsetHeight, lineCount);
    fn({ line, lineCount, ratio });
  };

  // biome-ignore lint/correctness/useExhaustiveDependencies: measure reads only refs
  useEffect(() => {
    if (!scrollRef) return;
    scrollRef.current = (pos) => {
      const el = ref.current;
      const content = contentRef.current;
      if (!el || !content) return;
      el.scrollTop = previewScrollTop(
        measure(content),
        pos,
        content.offsetHeight,
        el.scrollHeight - el.clientHeight,
      );
      applied.current = el.scrollTop;
    };
    return () => {
      scrollRef.current = null;
    };
  }, [scrollRef]);

  return (
    <section
      ref={ref}
      className={cn("overflow-y-auto", className)}
      style={{ fontSize }}
      aria-label="Preview"
      onScroll={onScrollSync ? onScroll : undefined}
    >
      <div
        ref={contentRef}
        className={cn(
          "markdown-body mx-auto px-6 py-4",
          NOTE_WIDTH_CLASS[width],
          NOTE_FONT_CLASS[font],
        )}
      />
    </section>
  );
}
