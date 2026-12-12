// "On this page": the table of contents of a rendered note. Built from the
// rendered headings (ids given by applyHeadingIds, see toc.ts), so it follows
// whatever the preview renders, also after a re-render. The active entry is
// tracked with one IntersectionObserver on the preview's scroll container,
// no scroll listeners.
//
// useToc runs once per view; its result feeds the column beside the read
// view (TocColumn, lg+) and the header's popover button (TocButton: below lg
// in the read view, always in the editor), which share TocList.
import { ListIcon } from "lucide-react";
import { type MouseEvent, useCallback, useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";
import { applyHeadingIds, type TocItem, tocItems } from "./toc";

/** The rendered note inside container (null until the lazy preview mounts, or while it is hidden). */
function contentOf(container: HTMLElement): HTMLElement | null {
  return container.querySelector<HTMLElement>(".markdown-body");
}

/** The preview's scroll container: its <section> (markdown never renders one). */
function scrollerOf(el: HTMLElement): HTMLElement | null {
  return el.closest("section");
}

function sameItems(a: readonly TocItem[], b: readonly TocItem[]): boolean {
  return (
    a.length === b.length &&
    a.every((x, i) => {
      const y = b[i];
      return y !== undefined && x.id === y.id && x.text === y.text && x.depth === y.depth;
    })
  );
}

function sameEls(a: readonly Element[], b: readonly Element[]): boolean {
  return a.length === b.length && a.every((x, i) => x === b[i]);
}

/** The heading a #hash names ("" / none = null). */
function hashTarget(content: HTMLElement): HTMLElement | null {
  const hash = window.location.hash.slice(1);
  if (!hash) return null;
  let id: string;
  try {
    id = decodeURIComponent(hash);
  } catch {
    return null;
  }
  const el = document.getElementById(id);
  return el && content.contains(el) ? el : null;
}

const reducedMotion = () => window.matchMedia("(prefers-reduced-motion: reduce)").matches;

/** Scrolls the preview pane (only it, not the page or the editor) so el is at its top. */
function scrollToHeading(el: HTMLElement, smooth: boolean) {
  const scroller = scrollerOf(el);
  const behavior: ScrollBehavior = smooth && !reducedMotion() ? "smooth" : "auto";
  if (!scroller) {
    el.scrollIntoView({ behavior, block: "start" });
    return;
  }
  const top =
    el.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop;
  scroller.scrollTo({ top: Math.max(0, top - 8), behavior });
}

interface Headings {
  items: TocItem[];
  /** Bumps when the heading elements are replaced (new HTML): the observer must watch the new ones. */
  gen: number;
}

/**
 * Gives the headings rendered inside container their ids and returns the
 * table of contents (empty below TOC_MIN_ITEMS). With hash, opening a URL
 * with a #hash scrolls to that heading once the note (docKey) has rendered.
 */
function useHeadings(
  container: HTMLElement | null,
  docKey: number,
  enabled: boolean,
  hash: boolean,
): Headings {
  const [state, setState] = useState<Headings>({ items: [], gen: 0 });
  const scrolledFor = useRef<number | null>(null);
  const els = useRef<HTMLElement[]>([]);

  useEffect(() => {
    if (!container || !enabled) {
      setState((s) => (s.items.length === 0 ? s : { items: [], gen: s.gen + 1 }));
      return;
    }
    let frame = 0;
    const update = () => {
      frame = 0;
      const content = contentOf(container);
      const headings = content ? applyHeadingIds(content) : [];
      const next = tocItems(headings);
      const nextEls = next
        .map((i) => document.getElementById(i.id))
        .filter((el): el is HTMLElement => el !== null && content?.contains(el) === true);
      const moved = !sameEls(els.current, nextEls);
      els.current = nextEls;
      setState((s) =>
        sameItems(s.items, next) && !moved
          ? s
          : { items: sameItems(s.items, next) ? s.items : next, gen: s.gen + 1 },
      );
      if (hash && content && scrolledFor.current !== docKey && content.childElementCount > 0) {
        scrolledFor.current = docKey;
        const target = hashTarget(content);
        if (target) scrollToHeading(target, false);
      }
    };
    // New HTML replaces the preview's children; ids written by update()
    // are attribute changes, which this observer doesn't watch.
    const mo = new MutationObserver(() => {
      if (!frame) frame = requestAnimationFrame(update);
    });
    mo.observe(container, { childList: true, subtree: true });
    update();
    return () => {
      mo.disconnect();
      if (frame) cancelAnimationFrame(frame);
    };
  }, [container, docKey, enabled, hash]);

  return state;
}

/** The entry whose heading was last scrolled into the top third of the scroll container. */
function useActiveHeading(
  container: HTMLElement | null,
  { items, gen }: Headings,
): [string | null, (id: string | null) => void] {
  const [active, setActive] = useState<string | null>(null);

  // biome-ignore lint/correctness/useExhaustiveDependencies: gen marks new heading elements
  useEffect(() => {
    const content = container && contentOf(container);
    if (!content || items.length === 0) return;
    const els = items
      .map((i) => document.getElementById(i.id))
      .filter((el): el is HTMLElement => el !== null && content.contains(el));
    const scroller = scrollerOf(content);
    const visible = new Set<string>();
    const order = new Map(els.map((el, i) => [el.id, i]));
    const io = new IntersectionObserver(
      (entries) => {
        let leftDown: string | null = null;
        for (const e of entries) {
          const id = e.target.id;
          if (e.isIntersecting) visible.add(id);
          else {
            visible.delete(id);
            // Scrolling up: the heading left through the bottom of the band,
            // so the section above it is the one being read.
            if (e.rootBounds && e.boundingClientRect.top >= e.rootBounds.bottom) leftDown = id;
          }
        }
        if (visible.size > 0) {
          const first = [...visible].sort((a, b) => (order.get(a) ?? 0) - (order.get(b) ?? 0))[0];
          if (first) setActive(first);
        } else if (leftDown !== null) {
          const i = order.get(leftDown) ?? 0;
          setActive((cur) => (cur === leftDown ? (els[i - 1]?.id ?? null) : cur));
        }
      },
      { root: scroller, rootMargin: "0px 0px -66% 0px", threshold: 0 },
    );
    for (const el of els) io.observe(el);
    return () => io.disconnect();
  }, [container, items, gen]);

  return [active, setActive];
}

export interface Toc {
  /** Empty: no table of contents (too few headings, preview hidden, or turned off). */
  items: TocItem[];
  active: string | null;
  /** Scrolls the preview to the heading and marks it active. */
  go: (id: string) => void;
}

/**
 * The table of contents of the preview rendered inside container (pass the
 * element from a callback ref, so a preview mounted later is found).
 * hash: the URL's #hash follows clicks and is scrolled to on open (read view).
 */
export function useToc(
  container: HTMLElement | null,
  docKey: number,
  { enabled = true, hash = false }: { enabled?: boolean; hash?: boolean } = {},
): Toc {
  const headings = useHeadings(container, docKey, enabled, hash);
  const [active, setActive] = useActiveHeading(container, headings);
  const go = useCallback(
    (id: string) => {
      const el = document.getElementById(id);
      if (!el || !container?.contains(el)) return;
      scrollToHeading(el, true);
      // Only the hash changes: no router navigation, the history state stays.
      if (hash) window.history.replaceState(window.history.state, "", `#${encodeURIComponent(id)}`);
      setActive(id);
    },
    [container, hash, setActive],
  );
  return { items: headings.items, active, go };
}

/** The entries as links; a plain click scrolls there (then onNavigate), a modified one acts like a link. */
function TocList({ toc, onNavigate }: { toc: Toc; onNavigate?: () => void }) {
  const onClick = (e: MouseEvent<HTMLAnchorElement>, id: string) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onNavigate?.();
    toc.go(id);
  };
  return (
    <ul className="flex flex-col gap-0.5">
      {toc.items.map((item) => (
        <li key={item.id}>
          <a
            href={`#${encodeURIComponent(item.id)}`}
            onClick={(e) => onClick(e, item.id)}
            aria-current={toc.active === item.id ? "location" : undefined}
            className={cn(
              "block truncate rounded-md px-2 py-1 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground",
              toc.active === item.id && "bg-accent font-medium text-foreground",
            )}
            style={{ paddingLeft: `${0.5 + item.depth * 0.75}rem` }}
            title={item.text}
          >
            {item.text}
          </a>
        </li>
      ))}
    </ul>
  );
}

/** The column beside the read view (lg+ only; below it TocButton takes over). */
export function TocColumn({ toc, side }: { toc: Toc; side: "left" | "right" }) {
  if (toc.items.length === 0) return null;
  return (
    <nav
      aria-label="On this page"
      className={cn(
        "hidden w-56 shrink-0 overflow-y-auto px-3 py-4 text-sm lg:block",
        side === "left" ? "order-first border-r" : "order-last border-l",
      )}
    >
      <p className="mb-2 px-2 font-medium text-muted-foreground text-xs uppercase tracking-wide">
        On this page
      </p>
      <TocList toc={toc} />
    </nav>
  );
}

/** "On this page" header button: the same list in a popover; a click scrolls there and closes it. */
export function TocButton({ toc, className }: { toc: Toc; className?: string }) {
  const [open, setOpen] = useState(false);
  // Closed by picking an entry: focus stays put instead of jumping back to the header.
  const picked = useRef(false);
  if (toc.items.length === 0) return null;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          className={className}
          aria-label="On this page"
          title="On this page"
        >
          <ListIcon />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-72 p-1 text-sm"
        onCloseAutoFocus={(e) => {
          if (picked.current) e.preventDefault();
          picked.current = false;
        }}
      >
        <nav aria-label="On this page">
          <p className="px-2 pt-1 pb-2 font-semibold text-sm">On this page</p>
          <div className="max-h-[60vh] overflow-y-auto">
            <TocList
              toc={toc}
              onNavigate={() => {
                picked.current = true;
                setOpen(false);
              }}
            />
          </div>
        </nav>
      </PopoverContent>
    </Popover>
  );
}
