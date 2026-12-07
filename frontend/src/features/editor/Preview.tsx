// Live Markdown preview: markdown-it (raw HTML off) → DOMPurify, with shiki
// code highlighting loaded on demand. Default export for React.lazy.
import DOMPurify from "dompurify";
import { type RefObject, useEffect, useMemo, useRef, useState } from "react";
import type { HighlighterCore } from "shiki/core";
import { cn } from "@/lib/utils";
import { getHighlighter, resolveLang, resolveTheme } from "./highlight";
import { createMarkdown, type RenderEnv, renderMarkdown } from "./markdown";
import { type Anchor, previewScrollTop, type ScrollPos } from "./scroll-sync";
import "./preview.css";

const DEBOUNCE_MS = 150;

export interface PreviewProps {
  source: string;
  categoryId: number | null;
  folder: string;
  syntaxTheme: string;
  /** px (note_text_size preference). */
  fontSize: number;
  /**
   * Synced scroll: Preview puts a "scroll to the editor's position" function
   * here; the editor calls it on scroll (no React re-render per scroll event).
   * Blocks then carry data-line, and the scroll is line-anchored.
   */
  scrollRef?: RefObject<((pos: ScrollPos) => void) | null>;
  className?: string;
  /** Debounce in ms before re-rendering after `source` changes; 0 renders right away (read view). */
  delay?: number;
  /** Serve attachments from this URL prefix instead of the category API (public share page). */
  attachmentBase?: string;
}

interface HighlightState {
  h: HighlighterCore | null;
  theme: string;
  /** Grammars (or the theme) the last render needed but were not loaded. */
  missing: Set<string>;
}

export default function Preview({
  source,
  categoryId,
  folder,
  syntaxTheme,
  fontSize,
  scrollRef,
  className,
  delay = DEBOUNCE_MS,
  attachmentBase,
}: PreviewProps) {
  const [html, setHtml] = useState("");
  const [loads, setLoads] = useState(0); // bumps when grammars arrive → re-render
  const ref = useRef<HTMLElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  // Block positions for the synced scroll; null = measure again on the next scroll.
  const anchors = useRef<Anchor[] | null>(null);
  const sourceLines = scrollRef !== undefined;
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
      const env: RenderEnv = { categoryId, folder, attachmentBase };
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
  }, [md, source, categoryId, folder, attachmentBase, syntaxTheme, loads, delay]);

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

  useEffect(() => {
    if (!scrollRef) return;
    scrollRef.current = (pos) => {
      const el = ref.current;
      const content = contentRef.current;
      if (!el || !content) return;
      if (!anchors.current) {
        const base = content.getBoundingClientRect().top;
        anchors.current = Array.from(content.querySelectorAll<HTMLElement>("[data-line]"), (b) => ({
          line: Number(b.dataset.line),
          top: b.getBoundingClientRect().top - base,
        })).sort((a, b) => a.line - b.line);
      }
      el.scrollTop = previewScrollTop(
        anchors.current,
        pos,
        content.offsetHeight,
        el.scrollHeight - el.clientHeight,
      );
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
    >
      <div
        ref={contentRef}
        className="markdown-body mx-auto max-w-3xl px-6 py-4"
        // biome-ignore lint/security/noDangerouslySetInnerHtml: markdown-it with html:false, then DOMPurify
        dangerouslySetInnerHTML={{ __html: html }}
      />
    </section>
  );
}
