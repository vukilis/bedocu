// Line-anchored synced scroll between the editor and the preview. The
// preview's block elements carry data-line (their first source line, 0-based,
// from markdown-it's token.map); the editor reports the source line at the top
// of its viewport, and the preview scrolls so the same spot is at its top,
// interpolating between the blocks around it. Large images or code blocks no
// longer drift the two apart the way a plain scroll ratio does.

/** Where the editor is scrolled. */
export interface ScrollPos {
  /** Source line at the top of the viewport, 0-based, with a fraction (12.5 = halfway through line 13). */
  line: number;
  /** Total source lines. */
  lineCount: number;
  /** Plain scroll ratio 0..1: used at both ends, and when the preview has no anchors. */
  ratio: number;
}

/** A preview block: its first source line and its offset from the top of the scrolled content. */
export interface Anchor {
  line: number;
  top: number;
}

/** The editor counts as scrolled to an end within this many pixels. */
export const EDGE_PX = 2;

/**
 * scrollTop for the preview: interpolates pos.line between the anchors around
 * it (sorted by line; for equal lines the first wins, e.g. a list item before
 * its paragraph). Before the first anchor it runs from 0, after the last one
 * to the content's end (contentHeight, at line lineCount). The ends follow the
 * ratio so the top and the bottom always line up.
 */
export function previewScrollTop(
  anchors: readonly Anchor[],
  pos: ScrollPos,
  contentHeight: number,
  maxScroll: number,
): number {
  if (maxScroll <= 0) return 0;
  if (anchors.length === 0 || pos.ratio <= 0 || pos.ratio >= 1) {
    return Math.min(Math.max(pos.ratio, 0), 1) * maxScroll;
  }
  let prev: Anchor = { line: 0, top: 0 };
  let next: Anchor = { line: Math.max(pos.lineCount, 1), top: contentHeight };
  let found = false;
  for (const a of anchors) {
    if (a.line <= pos.line) {
      if (!found || a.line > prev.line) prev = a;
      found = true;
    } else {
      next = a;
      break;
    }
  }
  const span = next.line - prev.line;
  const t = span > 0 ? Math.min(Math.max((pos.line - prev.line) / span, 0), 1) : 0;
  const top = prev.top + t * (next.top - prev.top);
  return Math.min(Math.max(top, 0), maxScroll);
}

/**
 * The inverse of previewScrollTop, for scrolling the preview: the source line
 * at the preview's scrollTop, interpolated between the blocks around it (by
 * their offset; for equal offsets the first wins). Before the first block it
 * runs from line 0 at the top, after the last one to lineCount at contentHeight.
 */
export function editorLineAt(
  anchors: readonly Anchor[],
  scrollTop: number,
  contentHeight: number,
  lineCount: number,
): number {
  let prev: Anchor = { line: 0, top: 0 };
  let next: Anchor = { line: Math.max(lineCount, 1), top: Math.max(contentHeight, scrollTop) };
  let found = false;
  for (const a of anchors) {
    if (a.top <= scrollTop) {
      if (!found || a.top > prev.top) prev = a;
      found = true;
    } else if (a.top < next.top) {
      next = a;
    }
  }
  const span = next.top - prev.top;
  const t = span > 0 ? Math.min(Math.max((scrollTop - prev.top) / span, 0), 1) : 0;
  const line = prev.line + t * (next.line - prev.line);
  return Math.min(Math.max(line, 0), Math.max(lineCount, 1));
}
