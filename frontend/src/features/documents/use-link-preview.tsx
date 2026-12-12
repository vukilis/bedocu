// Link hover preview: hovering or focusing a note link (/docs/... or /d/<id>)
// inside a rendered note shows, after OPEN_DELAY, a card with the target's
// title, path and first lines. One set of delegated listeners on the
// container, no per-link handlers; the card is a lazy chunk, fetched on the
// first hover. Not used on the public share page.
import { lazy, type ReactNode, type RefObject, Suspense, useEffect, useRef, useState } from "react";
import { NOTE_LINK } from "./link-target";

const loadCard = () => import("./LinkPreviewCard");
const LinkPreviewCard = lazy(loadCard);

const OPEN_DELAY = 400;
const CLOSE_DELAY = 150;

interface Target {
  anchor: HTMLAnchorElement;
  href: string;
}

/** Renders the hover card for note links inside container; put the returned node anywhere. */
export function useLinkPreview(container: RefObject<HTMLElement | null>): ReactNode {
  const [target, setTarget] = useState<Target | null>(null);
  // Timers and the link under the pointer, shared with the card's own hover.
  const ctl = useRef({ open: 0, close: 0, pending: null as HTMLAnchorElement | null });

  const cancelClose = () => window.clearTimeout(ctl.current.close);
  const scheduleClose = () => {
    const c = ctl.current;
    c.pending = null;
    window.clearTimeout(c.open);
    window.clearTimeout(c.close);
    c.close = window.setTimeout(() => setTarget(null), CLOSE_DELAY);
  };

  // biome-ignore lint/correctness/useExhaustiveDependencies: scheduleClose only touches refs and setState
  useEffect(() => {
    const root = container.current;
    if (!root) return;
    const c = ctl.current;
    const linkOf = (n: EventTarget | null): HTMLAnchorElement | null => {
      const a = n instanceof Element ? n.closest("a[href]") : null;
      return a instanceof HTMLAnchorElement &&
        root.contains(a) &&
        !a.target &&
        NOTE_LINK.test(a.getAttribute("href") ?? "")
        ? a
        : null;
    };
    const enter = (a: HTMLAnchorElement) => {
      window.clearTimeout(c.close);
      if (c.pending === a) return;
      c.pending = a;
      void loadCard();
      window.clearTimeout(c.open);
      c.open = window.setTimeout(() => {
        setTarget({ anchor: a, href: a.getAttribute("href") ?? "" });
      }, OPEN_DELAY);
    };
    const onEnter = (e: Event) => {
      const a = linkOf(e.target);
      if (a) enter(a);
    };
    const onLeave = (e: Event) => {
      const a = linkOf(e.target);
      if (!a) return;
      const to = (e as PointerEvent | FocusEvent).relatedTarget;
      if (to instanceof Node && a.contains(to)) return;
      scheduleClose();
    };
    root.addEventListener("pointerover", onEnter);
    root.addEventListener("pointerout", onLeave);
    root.addEventListener("focusin", onEnter);
    root.addEventListener("focusout", onLeave);
    return () => {
      root.removeEventListener("pointerover", onEnter);
      root.removeEventListener("pointerout", onLeave);
      root.removeEventListener("focusin", onEnter);
      root.removeEventListener("focusout", onLeave);
      window.clearTimeout(c.open);
      window.clearTimeout(c.close);
      c.pending = null;
    };
  }, [container]);

  // New HTML (or another note) removed the link: drop its card.
  useEffect(() => {
    const root = container.current;
    if (!root || !target) return;
    const mo = new MutationObserver(() => {
      if (!target.anchor.isConnected) setTarget(null);
    });
    mo.observe(root, { childList: true, subtree: true });
    return () => mo.disconnect();
  }, [container, target]);

  if (!target) return null;
  return (
    <Suspense fallback={null}>
      <LinkPreviewCard
        anchor={target.anchor}
        href={target.href}
        onPointerEnter={cancelClose}
        onPointerLeave={scheduleClose}
        onClose={() => {
          ctl.current.pending = null;
          setTarget(null);
        }}
      />
    </Suspense>
  );
}
