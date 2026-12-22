// "On this page": the table of contents of a rendered note. Built from the
// rendered headings (ids given by applyHeadingIds, see toc.ts), so it follows
// whatever the preview renders, also after a re-render. The active entry is
// tracked with one IntersectionObserver on the preview's scroll container,
// no scroll listeners.
//
// useToc runs once per view; its result feeds the column beside the read
// view (TocColumn, lg+) and the header button (TocButton: below lg in the
// read view, always in the editor), which opens a popover from md up and a
// bottom sheet on phones. All three show the same TocPanel: header with the
// section count and position, progress bar, the list on a rail, Back to top.
import { ArrowUpToLineIcon, TableOfContentsIcon } from "lucide-react";
import {
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  type Ref,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { DESKTOP_QUERY, useMediaQuery } from "@/lib/use-media-query";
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
  return byId(content, id);
}

/**
 * The element with id inside root. Not document.getElementById: in split
 * view the same note can be open in both panes, so ids repeat on the page.
 */
function byId(root: HTMLElement, id: string): HTMLElement | null {
  return root.querySelector<HTMLElement>(`#${CSS.escape(id)}`);
}

// Smooth scrolling is animated here, frame by frame, not with the browser's
// scrollTo({behavior: "smooth"}): in the editor the preview is scroll-synced
// with Monaco, whose echo writes scrollTop back into the preview and cancels
// a native smooth scroll halfway (Back to top then stops after a few pixels).
// Writing the position every frame wins over that echo. A wheel, touch, key
// or pointer press on the pane hands control back to the reader.
const running = new WeakMap<HTMLElement, () => void>();
const STOP_EVENTS = ["wheel", "touchstart", "pointerdown", "keydown"] as const;

const easeInOutCubic = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2);

/** Scrolls scroller to top (clamped), animated unless smooth is false. */
function scrollPane(scroller: HTMLElement, top: number, smooth: boolean) {
  running.get(scroller)?.();
  const max = Math.max(0, scroller.scrollHeight - scroller.clientHeight);
  const target = Math.min(max, Math.max(0, Math.round(top)));
  const from = scroller.scrollTop;
  const distance = target - from;
  if (!smooth || Math.abs(distance) < 2) {
    scroller.scrollTop = target;
    return;
  }
  // Longer jumps take a little longer, within 300–800 ms.
  const duration = Math.min(800, 300 + Math.sqrt(Math.abs(distance)) * 8);
  let frame = 0;
  let start: number | null = null;
  const stop = () => {
    cancelAnimationFrame(frame);
    for (const t of STOP_EVENTS) scroller.removeEventListener(t, stop);
    if (running.get(scroller) === stop) running.delete(scroller);
  };
  const step = (now: number) => {
    start ??= now;
    const t = Math.min(1, (now - start) / duration);
    scroller.scrollTop = from + distance * easeInOutCubic(t);
    if (t < 1) {
      frame = requestAnimationFrame(step);
      return;
    }
    // One more frame: settle where a scroll-sync echo may have nudged it.
    frame = requestAnimationFrame(() => {
      scroller.scrollTop = target;
      stop();
    });
  };
  for (const t of STOP_EVENTS) scroller.addEventListener(t, stop, { passive: true });
  running.set(scroller, stop);
  frame = requestAnimationFrame(step);
}

/** Scrolls the preview pane (only it, not the page or the editor) so el is at its top. */
function scrollToHeading(el: HTMLElement, smooth: boolean) {
  const scroller = scrollerOf(el);
  if (!scroller) {
    el.scrollIntoView({ behavior: smooth ? "smooth" : "auto", block: "start" });
    return;
  }
  const top =
    el.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop;
  scrollPane(scroller, top - 8, smooth);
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
        .map((i) => (content ? byId(content, i.id) : null))
        .filter((el): el is HTMLElement => el !== null);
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
      .map((i) => byId(content, i.id))
      .filter((el): el is HTMLElement => el !== null);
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
  /** Scrolls the preview back to its top (and drops the #hash in the read view). */
  top: () => void;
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
      const el = container ? byId(container, id) : null;
      if (!el) return;
      scrollToHeading(el, true);
      // Only the hash changes: no router navigation, the history state stays.
      if (hash) window.history.replaceState(window.history.state, "", `#${encodeURIComponent(id)}`);
      setActive(id);
    },
    [container, hash, setActive],
  );
  const top = useCallback(() => {
    const content = container && contentOf(container);
    if (!content) return;
    const scroller = scrollerOf(content);
    if (scroller) scrollPane(scroller, 0, true);
    else content.scrollIntoView({ behavior: "smooth", block: "start" });
    if (hash && window.location.hash) {
      const { pathname, search } = window.location;
      window.history.replaceState(window.history.state, "", pathname + search);
    }
    setActive(null);
  }, [container, hash, setActive]);
  return { items: headings.items, active, go, top };
}

/** Up/Down/Home/End move the focus between the entries of a list. */
function onListKeyDown(e: KeyboardEvent<HTMLUListElement>) {
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key)) return;
  const links = Array.from(e.currentTarget.querySelectorAll<HTMLAnchorElement>("a"));
  if (links.length === 0) return;
  const i = links.indexOf(document.activeElement as HTMLAnchorElement);
  const next =
    e.key === "Home"
      ? 0
      : e.key === "End"
        ? links.length - 1
        : e.key === "ArrowDown"
          ? Math.min(links.length - 1, i + 1)
          : Math.max(0, i < 0 ? 0 : i - 1);
  e.preventDefault();
  links[next]?.focus();
}

/** Scrolls scroller (only it) so el is visible, with a little margin. */
function keepInView(scroller: HTMLElement, el: HTMLElement) {
  const s = scroller.getBoundingClientRect();
  const r = el.getBoundingClientRect();
  const margin = 24;
  if (r.top < s.top + margin) scroller.scrollTop -= s.top + margin - r.top;
  else if (r.bottom > s.bottom - margin) scroller.scrollTop += r.bottom - (s.bottom - margin);
}

/** The current entry of the list inside root. */
function currentLink(root: HTMLElement | null): HTMLElement | null {
  return root?.querySelector<HTMLElement>('[aria-current="location"]') ?? null;
}

type Density = "compact" | "touch";

/**
 * The entries as links on a vertical rail: the active one lights its piece of
 * the rail in the accent colour. A plain click scrolls there (then
 * onNavigate), a modified one acts like a link. touch: taller rows for fingers.
 */
function TocList({
  toc,
  onNavigate,
  density = "compact",
}: {
  toc: Toc;
  onNavigate?: () => void;
  density?: Density;
}) {
  const onClick = (e: MouseEvent<HTMLAnchorElement>, id: string) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onNavigate?.();
    toc.go(id);
  };
  const touch = density === "touch";
  return (
    <ul className="flex flex-col border-border border-l" onKeyDown={onListKeyDown}>
      {toc.items.map((item) => {
        const current = toc.active === item.id;
        return (
          <li key={item.id}>
            <a
              href={`#${encodeURIComponent(item.id)}`}
              onClick={(e) => onClick(e, item.id)}
              aria-current={current ? "location" : undefined}
              className={cn(
                "-ml-px block truncate rounded-r-md border-l-2 border-transparent pr-2 leading-snug outline-none transition-[color,background-color,border-color] duration-150",
                "hover:border-foreground/25 hover:bg-accent/60 hover:text-foreground focus-visible:bg-accent focus-visible:text-foreground",
                touch ? "py-2.5" : "py-1.5",
                item.depth === 0
                  ? cn("text-foreground/75", touch ? "text-[0.9375rem]" : "text-[0.8125rem]")
                  : cn("text-muted-foreground", touch ? "text-sm" : "text-[0.78rem]"),
                current &&
                  "border-primary bg-primary/10 font-medium text-foreground hover:border-primary hover:bg-primary/15",
              )}
              style={{ paddingLeft: `${0.75 + item.depth * 0.85}rem` }}
              title={item.text}
            >
              {item.text}
            </a>
          </li>
        );
      })}
    </ul>
  );
}

/** Where the reader is: 0–1 through the entries (0 before the first heading). */
function progressOf(toc: Toc): { index: number; ratio: number } {
  const index = toc.active === null ? -1 : toc.items.findIndex((i) => i.id === toc.active);
  return { index, ratio: toc.items.length > 0 ? (index + 1) / toc.items.length : 0 };
}

/**
 * The panel every form shows. title: the heading element (a dialog title in
 * the sheet). listRef: the list's scroll container. Picking an entry or
 * Back to top calls onNavigate first (closes a popover or sheet).
 */
function TocPanel({
  toc,
  title,
  listRef,
  onNavigate,
  density = "compact",
  className,
  listClassName,
}: {
  toc: Toc;
  title: ReactNode;
  listRef?: Ref<HTMLDivElement>;
  onNavigate?: () => void;
  density?: Density;
  className?: string;
  listClassName?: string;
}) {
  const { index, ratio } = progressOf(toc);
  const count = toc.items.length;
  const touch = density === "touch";
  return (
    <div className={cn("flex min-h-0 flex-col", className)}>
      <div className={cn("flex items-center gap-2.5 px-3 pb-2.5", touch ? "pt-1" : "pt-3")}>
        <span
          className={cn(
            "flex shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary",
            touch ? "size-9" : "size-8",
          )}
        >
          <TableOfContentsIcon className="size-4" aria-hidden="true" />
        </span>
        <div className="min-w-0 flex-1">
          {title}
          <p className="text-muted-foreground text-xs">
            {count} {count === 1 ? "section" : "sections"}
          </p>
        </div>
        {index >= 0 && (
          <span
            className="shrink-0 rounded-full bg-muted px-2 py-0.5 font-medium text-[0.6875rem] text-muted-foreground tabular-nums"
            title="Current section"
          >
            {index + 1} / {count}
          </span>
        )}
      </div>
      <div
        className="h-0.5 shrink-0 bg-muted"
        role="progressbar"
        aria-label="Reading progress"
        aria-valuemin={0}
        aria-valuemax={count}
        aria-valuenow={index + 1}
      >
        <div
          className="h-full rounded-r-full bg-primary transition-[width] duration-300 ease-out motion-reduce:transition-none"
          style={{ width: `${ratio * 100}%` }}
        />
      </div>
      <div
        ref={listRef}
        className={cn(
          "min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 py-2.5",
          listClassName,
        )}
      >
        <TocList toc={toc} onNavigate={onNavigate} density={density} />
      </div>
      <div className="shrink-0 border-t bg-muted/30 p-1">
        <button
          type="button"
          disabled={index < 0}
          onClick={() => {
            onNavigate?.();
            toc.top();
          }}
          className={cn(
            "flex w-full items-center gap-2 rounded-md px-2.5 text-muted-foreground text-xs outline-none transition-colors hover:bg-accent hover:text-foreground focus-visible:bg-accent focus-visible:text-foreground disabled:pointer-events-none disabled:opacity-50",
            touch ? "py-2.5 text-sm" : "py-1.5",
          )}
        >
          <ArrowUpToLineIcon className="size-3.5" aria-hidden="true" />
          Back to top
        </button>
      </div>
    </div>
  );
}

const panelTitle = "font-semibold text-sm leading-tight";

/** The column beside the read view (lg+ only; below it TocButton takes over). */
export function TocColumn({ toc, side }: { toc: Toc; side: "left" | "right" }) {
  const listRef = useRef<HTMLDivElement>(null);
  // Follow the reader: keep the current entry visible in the column's own list.
  // biome-ignore lint/correctness/useExhaustiveDependencies: runs when the active entry changes
  useEffect(() => {
    const list = listRef.current;
    const cur = currentLink(list);
    if (list && cur) keepInView(list, cur);
  }, [toc.active]);
  if (toc.items.length === 0) return null;
  return (
    <nav
      aria-label="On this page"
      className={cn(
        "hidden w-64 shrink-0 flex-col bg-muted/20 lg:flex",
        side === "left" ? "order-first border-r" : "order-last border-l",
      )}
    >
      <TocPanel
        toc={toc}
        title={<p className={panelTitle}>On this page</p>}
        listRef={listRef}
        className="flex-1 pt-2"
        listClassName="px-4 py-3"
      />
    </nav>
  );
}

/**
 * "On this page" header button: the panel in a popover from md up, in a
 * bottom sheet on phones; picking an entry scrolls there and closes it.
 */
export function TocButton({ toc, className }: { toc: Toc; className?: string }) {
  const [open, setOpen] = useState(false);
  const desktop = useMediaQuery(DESKTOP_QUERY);
  // Closed by picking an entry: focus stays put instead of jumping back to the header.
  const picked = useRef(false);
  const listRef = useRef<HTMLDivElement>(null);
  if (toc.items.length === 0) return null;
  const close = () => {
    picked.current = true;
    setOpen(false);
  };
  // Start on the section being read, scrolled into the list's view.
  const onOpenAutoFocus = (e: Event) => {
    const list = listRef.current;
    const cur = currentLink(list);
    if (!list || !cur) return;
    e.preventDefault();
    cur.focus({ preventScroll: true });
    list.scrollTop = cur.offsetTop - list.clientHeight / 2 + cur.offsetHeight / 2;
  };
  const onCloseAutoFocus = (e: Event) => {
    if (picked.current) e.preventDefault();
    picked.current = false;
  };
  const trigger = (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      className={cn(open && "bg-accent text-foreground", className)}
      aria-label="On this page"
      title="On this page"
      onClick={desktop ? undefined : () => setOpen(true)}
    >
      <TableOfContentsIcon />
    </Button>
  );

  if (!desktop) {
    return (
      <>
        {trigger}
        <Sheet open={open} onOpenChange={setOpen}>
          <SheetContent
            side="bottom"
            showCloseButton={false}
            className="max-h-[75dvh] gap-0 rounded-t-2xl pb-[env(safe-area-inset-bottom)]"
            onOpenAutoFocus={onOpenAutoFocus}
            onCloseAutoFocus={onCloseAutoFocus}
          >
            <div className="mx-auto mt-2.5 mb-2 h-1 w-10 shrink-0 rounded-full bg-muted-foreground/30" />
            <SheetDescription className="sr-only">Sections of this note</SheetDescription>
            <nav aria-label="On this page" className="flex min-h-0 flex-1 flex-col">
              <TocPanel
                toc={toc}
                title={<SheetTitle className={panelTitle}>On this page</SheetTitle>}
                listRef={listRef}
                onNavigate={close}
                density="touch"
              />
            </nav>
          </SheetContent>
        </Sheet>
      </>
    );
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent
        align="end"
        sideOffset={6}
        className="flex max-h-[min(70vh,32rem)] w-80 flex-col overflow-hidden rounded-xl p-0 text-sm shadow-lg"
        onOpenAutoFocus={onOpenAutoFocus}
        onCloseAutoFocus={onCloseAutoFocus}
      >
        <nav aria-label="On this page" className="flex min-h-0 flex-1 flex-col">
          <TocPanel
            toc={toc}
            title={<p className={panelTitle}>On this page</p>}
            listRef={listRef}
            onNavigate={close}
          />
        </nav>
      </PopoverContent>
    </Popover>
  );
}
