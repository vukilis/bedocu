// Hover cards inside a rendered note: hovering or focusing an element that
// `find` accepts opens its card after OPEN_DELAY. One set of delegated
// listeners on the container, no per-element handlers. Shared by the link
// preview (use-link-preview.tsx) and the user card (use-user-card.tsx).
import { useEffect, useRef, useState } from "react";

const OPEN_DELAY = 400;
const CLOSE_DELAY = 150;

export interface HoverCardOptions {
  /** The element at or around `el` that has a card; null = none. */
  find: (el: Element) => HTMLElement | null;
  /** Fetches the card's lazy chunk (on the first hover). */
  load: () => Promise<unknown>;
  /** A click, tap, Enter or Space on the element opens the card at once. */
  openOnClick?: boolean;
}

/** Props of an open card, for HoverCardPopover. */
export interface HoverCard {
  anchor: HTMLElement;
  onPointerEnter: () => void;
  onPointerLeave: () => void;
  onClose: () => void;
}

/** The open card inside root, or null. `options` must be stable (a module constant). */
export function useHoverCard(
  root: HTMLElement | null,
  options: HoverCardOptions,
): HoverCard | null {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  // Timers and the element under the pointer, shared with the card's own hover.
  const ctl = useRef({ open: 0, close: 0, pending: null as HTMLElement | null });

  const scheduleClose = () => {
    const c = ctl.current;
    c.pending = null;
    window.clearTimeout(c.open);
    window.clearTimeout(c.close);
    c.close = window.setTimeout(() => setAnchor(null), CLOSE_DELAY);
  };

  // biome-ignore lint/correctness/useExhaustiveDependencies: scheduleClose only touches refs and setState
  useEffect(() => {
    if (!root) return;
    const c = ctl.current;
    const { find, load, openOnClick } = options;
    const targetOf = (n: EventTarget | null): HTMLElement | null => {
      const el = n instanceof Element ? find(n) : null;
      return el && root.contains(el) ? el : null;
    };
    const onEnter = (e: Event) => {
      const el = targetOf(e.target);
      if (!el) return;
      window.clearTimeout(c.close);
      if (c.pending === el) return;
      c.pending = el;
      void load();
      window.clearTimeout(c.open);
      c.open = window.setTimeout(() => setAnchor(el), OPEN_DELAY);
    };
    const onLeave = (e: Event) => {
      const el = targetOf(e.target);
      if (!el) return;
      const to = (e as PointerEvent | FocusEvent).relatedTarget;
      if (to instanceof Node && el.contains(to)) return;
      scheduleClose();
    };
    const openNow = (el: HTMLElement) => {
      window.clearTimeout(c.open);
      window.clearTimeout(c.close);
      c.pending = el;
      setAnchor(el);
    };
    const onClick = (e: Event) => {
      const el = targetOf(e.target);
      if (el) openNow(el);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      const el = targetOf(e.target);
      if (!el) return;
      e.preventDefault(); // Space would scroll the note
      openNow(el);
    };
    root.addEventListener("pointerover", onEnter);
    root.addEventListener("pointerout", onLeave);
    root.addEventListener("focusin", onEnter);
    root.addEventListener("focusout", onLeave);
    if (openOnClick) {
      root.addEventListener("click", onClick);
      root.addEventListener("keydown", onKeyDown);
    }
    return () => {
      root.removeEventListener("pointerover", onEnter);
      root.removeEventListener("pointerout", onLeave);
      root.removeEventListener("focusin", onEnter);
      root.removeEventListener("focusout", onLeave);
      root.removeEventListener("click", onClick);
      root.removeEventListener("keydown", onKeyDown);
      window.clearTimeout(c.open);
      window.clearTimeout(c.close);
      c.pending = null;
    };
  }, [root, options]);

  // New HTML (or another note) removed the element: drop its card.
  useEffect(() => {
    if (!root || !anchor) return;
    const mo = new MutationObserver(() => {
      if (!anchor.isConnected) setAnchor(null);
    });
    mo.observe(root, { childList: true, subtree: true });
    return () => mo.disconnect();
  }, [root, anchor]);

  if (!anchor) return null;
  return {
    anchor,
    onPointerEnter: () => window.clearTimeout(ctl.current.close),
    onPointerLeave: scheduleClose,
    onClose: () => {
      ctl.current.pending = null;
      setAnchor(null);
    },
  };
}
