// Present (v8.0.0): a note as full-screen slides (lazy chunk, opened from
// the read view's ⋮ menu or a follow link). The presenter may go live:
// followers who open the follow link get the presenter's slide over the
// event stream (polled while it is down). Default export for React.lazy.
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  CopyIcon,
  MaximizeIcon,
  MinimizeIcon,
  RadioIcon,
  SquareIcon,
  UsersIcon,
  XIcon,
} from "lucide-react";
import {
  lazy,
  Suspense,
  type TouchEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { useNoteRefs } from "@/features/documents/note-refs";
import { noteFont } from "@/features/documents/reading";
import { DEFAULT_SYNTAX_THEME } from "@/features/editor/highlight";
import { loadPreview } from "@/features/editor/preload";
import { useEmbeds } from "@/features/embeds/use-embeds";
import { useMe } from "@/lib/api/auth";
import { useEmojiMap } from "@/lib/api/emojis";
import { apiErrorMessage } from "@/lib/api/errors";
import { newLockToken } from "@/lib/api/locks";
import { usePreferences } from "@/lib/api/preferences";
import {
  activePresentation,
  endPresentation,
  FOLLOW_POLL_MS,
  followPresentation,
  getPresentation,
  PRESENT_HEARTBEAT_MS,
  putPresentation,
  unfollowPresentation,
} from "@/lib/api/present";
import type { Document, Presentation } from "@/lib/api/types";
import { onLiveEvent, useLiveConnected } from "@/lib/live";
import { cn } from "@/lib/utils";
import { clampSlide, slideScale, splitSlides } from "./slides";

const Preview = lazy(loadPreview);

export type PresentMode = "present" | "watch";

function useSlideScale(): number {
  const [scale, setScale] = useState(() => slideScale(window.innerWidth, window.innerHeight));
  useEffect(() => {
    const onResize = () => setScale(slideScale(window.innerWidth, window.innerHeight));
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);
  return scale;
}

/** The follow link of a note's live presentation. */
export function followLink(docId: number): string {
  return `${window.location.origin}/d/${docId}?present=watch`;
}

/** Keys of the slide show (fixed like Esc, not in the shortcuts registry). */
function slideKey(e: KeyboardEvent, count: number): number | "close" | null {
  if (e.altKey || e.ctrlKey || e.metaKey) return null;
  switch (e.key) {
    case "ArrowRight":
    case "ArrowDown":
    case "PageDown":
    case " ":
    case "Enter":
      return e.shiftKey && e.key === " " ? -1 : 1;
    case "ArrowLeft":
    case "ArrowUp":
    case "PageUp":
    case "Backspace":
      return -1;
    case "Home":
      return -count;
    case "End":
      return count;
    case "Escape":
      return "close";
  }
  return null;
}

/**
 * The presenter's live session: off until "Go live"; then PUT on start,
 * on each slide change and every 30 s, DELETE on stop, unmount and pagehide.
 */
function useLiveSession(docId: number, slide: number, slides: number) {
  const [token] = useState(newLockToken);
  const [on, setOn] = useState(false);
  const [busy, setBusy] = useState(false);
  const [followers, setFollowers] = useState(0);
  const [conflict, setConflict] = useState<Presentation | null>(null);
  const pos = useRef({ slide, slides });
  pos.current = { slide, slides };
  const onRef = useRef(on);
  onRef.current = on;
  // The position the server has, so a slide change sends once.
  const sent = useRef("");

  const send = useCallback(
    async (force = false) => {
      const at = pos.current;
      try {
        const r = await putPresentation(docId, { token, ...at, force });
        sent.current = `${at.slide}/${at.slides}`;
        setFollowers(r?.presentation?.followers ?? 0);
        setConflict(null);
        setOn(true);
      } catch (err) {
        const other = activePresentation(err);
        if (other) {
          if (onRef.current) toast.info("Another tab took over the presentation");
          setConflict(other);
          setOn(false);
        } else if (!onRef.current) {
          toast.error(apiErrorMessage(err, "Could not start the live presentation."));
        }
      }
    },
    [docId, token],
  );

  const start = useCallback(
    async (force = false) => {
      setBusy(true);
      await send(force);
      setBusy(false);
    },
    [send],
  );

  const stop = useCallback(() => {
    setOn(false);
    setFollowers(0);
    void endPresentation(docId, token).catch(() => {});
  }, [docId, token]);

  // Slide changes while live.
  useEffect(() => {
    if (on && sent.current !== `${slide}/${slides}`) void send();
  }, [on, slide, slides, send]);

  useEffect(() => {
    if (!on) return;
    const t = window.setInterval(() => void send(), PRESENT_HEARTBEAT_MS);
    const leave = () => void endPresentation(docId, token).catch(() => {});
    window.addEventListener("pagehide", leave);
    return () => {
      window.clearInterval(t);
      window.removeEventListener("pagehide", leave);
    };
  }, [on, send, docId, token]);

  // Leaving the slide show ends a live session.
  useEffect(
    () => () => {
      if (onRef.current) void endPresentation(docId, token).catch(() => {});
    },
    [docId, token],
  );

  return { on, busy, followers, conflict, start, stop };
}

/**
 * A follower: registers on open and every 30 s; the slide comes from those
 * answers, presentation.slide events and (stream down) a 2 s poll. Calls
 * onEnded once the presentation is over.
 */
function useFollow(docId: number, enabled: boolean, onEnded: () => void) {
  const [token] = useState(newLockToken);
  const [state, setState] = useState<Presentation | null>(null);
  const live = useLiveConnected();
  const ended = useRef(onEnded);
  ended.current = onEnded;

  useEffect(() => {
    if (!enabled) return;
    let active = true;
    const apply = (p: Presentation | null) => {
      if (!active) return;
      if (p === null) {
        active = false;
        ended.current();
      } else setState(p);
    };
    const beat = () =>
      void followPresentation(docId, token).then(
        (r) => apply(r?.presentation ?? null),
        () => {}, // keep following; the next beat retries
      );
    const leave = () => void unfollowPresentation(docId, token).catch(() => {});
    beat();
    const t = window.setInterval(beat, PRESENT_HEARTBEAT_MS);
    const off = onLiveEvent((e) => {
      if (e.document_id !== docId) return;
      if (e.type === "presentation.ended") apply(null);
      else if (e.type === "presentation.slide" || e.type === "presentation.started") {
        const slide = e.meta?.slide;
        const slides = e.meta?.slides;
        if (typeof slide === "number") {
          setState((s) =>
            s ? { ...s, slide, slides: typeof slides === "number" ? slides : s.slides } : s,
          );
        }
        if (e.type === "presentation.started") beat();
      }
    });
    window.addEventListener("pagehide", leave);
    return () => {
      active = false;
      off();
      window.clearInterval(t);
      window.removeEventListener("pagehide", leave);
      leave();
    };
  }, [docId, token, enabled]);

  // The stream is down: poll the slide.
  useEffect(() => {
    if (!enabled || live) return;
    const t = window.setInterval(
      () =>
        void getPresentation(docId).then(
          (r) => (r.presentation ? setState(r.presentation) : ended.current()),
          () => {},
        ),
      FOLLOW_POLL_MS,
    );
    return () => window.clearInterval(t);
  }, [docId, enabled, live]);

  return state;
}

export default function PresentOverlay({
  doc,
  mode,
  onClose,
}: {
  doc: Document;
  mode: PresentMode;
  onClose: () => void;
}) {
  const prefs = usePreferences().data;
  const me = useMe().data;
  const refs = useNoteRefs(doc.project_id, doc.dir);
  const emojis = useEmojiMap();
  const embeds = useEmbeds();
  const slides = useMemo(() => splitSlides(doc.content), [doc.content]);
  const count = Math.max(1, slides.length);
  const [own, setOwn] = useState(0);
  const following = mode === "watch";

  // Esc may both leave full screen and arrive as a key: close once.
  const closed = useRef(false);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const close = useRef(() => {
    if (closed.current) return;
    closed.current = true;
    onCloseRef.current();
  });
  const presentation = useFollow(doc.id, following, () => {
    toast.info("The presentation ended");
    close.current();
  });
  const slide = clampSlide(following ? (presentation?.slide ?? 0) : own, count);
  const session = useLiveSession(doc.id, slide, count);

  const go = useCallback((delta: number) => setOwn((i) => clampSlide(i + delta, count)), [count]);

  // Full screen on the overlay; the fixed overlay stays when it is refused
  // (no user gesture, e.g. a watch link). Leaving full screen with Esc closes;
  // the "Exit full screen" button keeps presenting (and the live session) in
  // the fixed overlay.
  const root = useRef<HTMLDivElement>(null);
  const [full, setFull] = useState(false);
  const keepOpen = useRef(false);
  const enterFull = useCallback(() => {
    const el = root.current;
    if (!el?.requestFullscreen || document.fullscreenElement) return;
    el.requestFullscreen().catch(() => {});
  }, []);
  const exitFull = useCallback(() => {
    if (document.fullscreenElement !== root.current) return;
    keepOpen.current = true;
    document.exitFullscreen().catch(() => {
      keepOpen.current = false;
    });
  }, []);
  useEffect(() => {
    enterFull();
    let was = false;
    const onChange = () => {
      // An embed in a slide went full screen itself: nothing changes here.
      const el = document.fullscreenElement;
      if (el !== root.current && root.current?.contains(el)) return;
      const now = el === root.current;
      setFull(now);
      if (was && !now && !keepOpen.current) close.current();
      keepOpen.current = false;
      was = now;
    };
    document.addEventListener("fullscreenchange", onChange);
    return () => {
      document.removeEventListener("fullscreenchange", onChange);
      if (document.fullscreenElement === root.current)
        void document.exitFullscreen().catch(() => {});
    };
  }, [enterFull]);

  useEffect(() => {
    root.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      const k = slideKey(e, count);
      if (k === null) return;
      // Enter and Space on a focused button press it.
      const onButton = e.target instanceof HTMLElement && e.target.closest("button") !== null;
      if (onButton && (e.key === "Enter" || e.key === " ")) return;
      e.preventDefault();
      e.stopPropagation();
      if (k === "close") close.current();
      else if (!following) go(k);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [count, following, go]);

  const copyLink = () =>
    void navigator.clipboard.writeText(followLink(doc.id)).then(
      () => toast.success("Watch link copied"),
      () => toast.error("Could not copy the link."),
    );

  const baseSize = prefs?.note_text_size ?? 16;
  const scale = useSlideScale();

  // Swipe left/right on the slide moves the presenter (not inside code or
  // tables, which scroll sideways).
  const swipe = useRef<{ x: number; y: number } | null>(null);
  const onTouchStart = (e: TouchEvent) => {
    const t = e.touches[0];
    const inScroller = e.target instanceof Element && e.target.closest("pre, table") !== null;
    swipe.current =
      following || inScroller || e.touches.length > 1 || !t ? null : { x: t.clientX, y: t.clientY };
  };
  const onTouchEnd = (e: TouchEvent) => {
    const start = swipe.current;
    swipe.current = null;
    const t = e.changedTouches[0];
    if (!start || !t) return;
    const dx = t.clientX - start.x;
    const dy = t.clientY - start.y;
    if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.5) go(dx < 0 ? 1 : -1);
  };
  const conflict = session.conflict;

  return (
    <div
      ref={root}
      tabIndex={-1}
      role="dialog"
      aria-modal="true"
      aria-label={`Presenting ${doc.title || "Untitled"}`}
      className="fixed inset-0 z-50 flex flex-col bg-background text-foreground outline-none"
    >
      <div className="flex items-center gap-1 border-b px-2 pt-[max(0.375rem,env(safe-area-inset-top))] pb-1.5 text-muted-foreground text-xs sm:gap-2 sm:px-3">
        <span className="min-w-0 flex-1 truncate font-medium text-foreground text-sm">
          {doc.title || "Untitled"}
        </span>
        {following && presentation && (
          <span
            className="flex min-w-0 max-w-[45%] shrink items-center gap-1 whitespace-nowrap"
            title={`Watching ${presentation.presenter.username}`}
          >
            <RadioIcon className="size-3.5 shrink-0 text-red-500" aria-hidden="true" />
            <span className="hidden sm:inline">Watching</span>
            <span className="truncate">{presentation.presenter.username}</span>
          </span>
        )}
        {!following &&
          (session.on ? (
            <>
              <span
                className="flex shrink-0 items-center gap-1 whitespace-nowrap"
                title="Watching now"
              >
                <RadioIcon className="size-3.5 animate-pulse text-red-500" aria-hidden="true" />
                <span className="hidden sm:inline">Live</span>
                <UsersIcon className="ml-1 size-3.5" aria-hidden="true" />
                {session.followers}
              </span>
              <Button
                size="sm"
                variant="ghost"
                className="max-sm:size-8 max-sm:px-0"
                onClick={copyLink}
                title="Copy watch link"
                aria-label="Copy watch link"
              >
                <CopyIcon />
                <span className="hidden sm:inline">Copy watch link</span>
              </Button>
              <Button
                size="sm"
                variant="ghost"
                className="max-sm:size-8 max-sm:px-0"
                onClick={session.stop}
                title="Stop live"
                aria-label="Stop live"
              >
                <SquareIcon />
                <span className="hidden sm:inline">Stop live</span>
              </Button>
            </>
          ) : conflict ? (
            <>
              <span className="min-w-0 truncate">
                {conflict.presenter.id === me?.id
                  ? "You are presenting this note in another tab"
                  : `${conflict.presenter.username} is presenting this note`}
              </span>
              {conflict.presenter.id === me?.id && (
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={session.busy}
                  onClick={() => void session.start(true)}
                >
                  Take over
                </Button>
              )}
            </>
          ) : (
            <Button
              size="sm"
              variant="ghost"
              disabled={session.busy}
              onClick={() => void session.start()}
              title="Viewers with the watch link see your current slide"
              aria-label="Go live"
            >
              <RadioIcon />
              Go live
            </Button>
          ))}
        {document.fullscreenEnabled && (
          <Button
            size="icon"
            variant="ghost"
            className="size-8"
            onClick={full ? exitFull : enterFull}
            title={full ? "Exit full screen" : "Full screen"}
            aria-label={full ? "Exit full screen" : "Full screen"}
          >
            {full ? <MinimizeIcon /> : <MaximizeIcon />}
          </Button>
        )}
        <Button
          size="icon"
          variant="ghost"
          className="size-8"
          onClick={() => close.current()}
          title="Leave (Esc)"
          aria-label="Leave the presentation"
        >
          <XIcon />
        </Button>
      </div>
      <div
        className="flex min-h-0 flex-1 flex-col"
        onTouchStart={onTouchStart}
        onTouchEnd={onTouchEnd}
      >
        <Suspense fallback={<div className="flex-1" />}>
          <Preview
            className={cn(
              "my-auto max-h-full min-h-0 w-full",
              "[&_.markdown-body]:max-w-5xl [&_.markdown-body]:px-4 [&_.markdown-body]:py-5 sm:[&_.markdown-body]:px-8 sm:[&_.markdown-body]:py-8 lg:[&_.markdown-body]:px-10 lg:[&_.markdown-body]:py-10",
              // Long words wrap, headings balance their lines, wide tables
              // scroll sideways instead of being cut off.
              "[&_.markdown-body]:[overflow-wrap:break-word] [&_.markdown-body_:is(h1,h2,h3)]:[text-wrap:balance]",
              "[&_.markdown-body_table]:block [&_.markdown-body_table]:max-w-full [&_.markdown-body_table]:overflow-x-auto",
              "max-sm:[&_.markdown-body_:is(td,th)]:whitespace-nowrap",
              "[&_.markdown-body_img]:h-auto [&_.markdown-body_img]:max-w-full",
            )}
            source={slides[slide] ?? ""}
            projectId={doc.project_id}
            dir={doc.dir}
            noteDir={refs.dir}
            mentions={refs.mentions}
            me={refs.me}
            docType={doc.type}
            emojis={emojis}
            embeds={embeds}
            syntaxTheme={prefs?.syntax_theme ?? DEFAULT_SYNTAX_THEME}
            fontSize={Math.round(baseSize * scale)}
            font={noteFont(prefs?.note_font)}
            delay={0}
          />
        </Suspense>
      </div>
      <div className="flex items-center justify-center gap-3 border-t px-3 pt-1.5 pb-[max(0.375rem,env(safe-area-inset-bottom))] text-muted-foreground text-sm">
        {!following && (
          <Button
            size="icon"
            variant="ghost"
            className="size-10 sm:size-8"
            disabled={slide === 0}
            onClick={() => go(-1)}
            aria-label="Previous slide"
          >
            <ChevronLeftIcon />
          </Button>
        )}
        <span className="tabular-nums" aria-live="polite">
          {slide + 1} / {count}
        </span>
        {!following && (
          <Button
            size="icon"
            variant="ghost"
            className="size-10 sm:size-8"
            disabled={slide >= count - 1}
            onClick={() => go(1)}
            aria-label="Next slide"
          >
            <ChevronRightIcon />
          </Button>
        )}
      </div>
    </div>
  );
}
