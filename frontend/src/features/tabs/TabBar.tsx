import { useQuery } from "@tanstack/react-query";
import { Link, useRouterState } from "@tanstack/react-router";
import FileQuestionIcon from "lucide-react/icons/file-question-mark";
import LinkIcon from "lucide-react/icons/link";
import PinIcon from "lucide-react/icons/pin";
import PinOffIcon from "lucide-react/icons/pin-off";
import XIcon from "lucide-react/icons/x";
import { type DragEvent, useEffect, useRef, useState } from "react";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuShortcut,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { useCopyLink } from "@/features/documents/DocumentActions";
import { sectionAreaOf } from "@/features/sidebar/sections";
import { isApiError } from "@/lib/api/client";
import { useCollections } from "@/lib/api/collections";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { usePreferences } from "@/lib/api/preferences";
import { useProjectDocuments, useProjects } from "@/lib/api/projects";
import type { DocumentSummary } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { formatCombo } from "@/lib/shortcuts";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { pinnedTabs, tabsMode } from "./options";
import { tabLink, useTabs, useTabsState } from "./store";
import { closable, type NoteTab } from "./tabs";

/** dataTransfer type of a dragged tab. */
const MIME = "application/x-bedocu-tab";

/** An open Radix dialog or popover, or the presentation (Monaco keeps closed role="dialog" widgets around). */
const OPEN_DIALOG =
  '[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"], [aria-modal="true"]';

/** The open notes above the page (md+; hidden while nothing is open and on Settings and Admin). */
export function TabBar() {
  const { enabled, move } = useTabs();
  const { tabs, active } = useTabsState();
  const [dragged, setDragged] = useState<number | null>(null);
  const [drop, setDrop] = useState<number | null>(null);
  const inSection = useRouterState({
    select: (s) => sectionAreaOf(s.location.pathname) !== null,
  });
  const compact = tabsMode(usePreferences().data?.tabs_mode) === "compact";
  useTabShortcuts();
  if (!enabled || inSection || tabs.length === 0) return null;

  const endDrag = () => {
    setDragged(null);
    setDrop(null);
  };
  /** The gap (0..n) the pointer is nearest to over the tab at `i`. */
  const gap = (e: DragEvent, i: number) => {
    const r = e.currentTarget.getBoundingClientRect();
    return e.clientX < r.left + r.width / 2 ? i : i + 1;
  };

  return (
    <nav aria-label="Open notes" data-tab-bar className="shrink-0 border-b bg-muted/40">
      <ul
        className={cn(
          "flex overflow-x-auto overflow-y-hidden [scrollbar-width:none]",
          compact ? "h-7" : "h-9",
        )}
        onWheel={(e) => {
          if (e.deltaX === 0) e.currentTarget.scrollLeft += e.deltaY;
        }}
      >
        {tabs.map((tab, i) => (
          <TabItem
            key={tab.id}
            tab={tab}
            compact={compact}
            active={tab.id === active}
            dragging={tab.id === dragged}
            dropSide={
              dragged === null
                ? null
                : drop === i
                  ? "before"
                  : drop === i + 1 && i === tabs.length - 1
                    ? "after"
                    : null
            }
            onDragStart={(e) => {
              e.dataTransfer.setData(MIME, String(tab.id));
              e.dataTransfer.effectAllowed = "move";
              setDragged(tab.id);
            }}
            onDragOver={(e) => {
              if (dragged === null) return;
              e.preventDefault();
              e.dataTransfer.dropEffect = "move";
              setDrop(gap(e, i));
            }}
            onDrop={(e) => {
              if (dragged === null) return;
              e.preventDefault();
              const to = gap(e, i);
              const from = tabs.findIndex((t) => t.id === dragged);
              move(dragged, to > from ? to - 1 : to);
              endDrag();
            }}
            onDragEnd={endDrag}
          />
        ))}
      </ul>
    </nav>
  );
}

/** Global shortcuts; ignored while a dialog (or a presentation) is open. */
function useTabShortcuts() {
  const { enabled, store, step, close, reopen, pin } = useTabs();
  const keys = useShortcuts();
  const run = (fn: () => void) => (e: KeyboardEvent) => {
    if (document.querySelector(OPEN_DIALOG)) return;
    e.preventDefault();
    fn();
  };
  const onActive = (fn: (tab: NoteTab) => void) =>
    run(() => {
      const tab = store.state.tabs.find((t) => t.id === store.state.active);
      if (tab) fn(tab);
    });
  const repeat = { enabled, repeat: true };
  useShortcut(
    keys.tab_next,
    run(() => step(1)),
    repeat,
  );
  useShortcut(
    keys.tab_prev,
    run(() => step(-1)),
    repeat,
  );
  useShortcut(
    keys.tab_close,
    onActive((t) => close([t.id])),
    { enabled },
  );
  useShortcut(keys.tab_reopen, run(reopen), { enabled });
  useShortcut(
    keys.tab_pin,
    onActive((t) => pin(t.id, !t.pinned)),
    { enabled },
  );
}

/**
 * A tab's note from its project's document list, which the sidebar already
 * keeps fresh. The note itself is asked only when the list can't tell: the
 * project isn't known yet, or the note is no longer in it (moved to another
 * project, archived, deleted or hidden).
 */
function useTabNote(tab: NoteTab): { doc?: DocumentSummary; gone: boolean } {
  const { setProject } = useTabs();
  const list = useProjectDocuments(tab.pid ?? 0, { enabled: tab.pid !== undefined });
  const listed = list.data?.find((d) => d.id === tab.id);
  const ask = !listed && (tab.pid === undefined || !list.isPending);
  const own = useQuery({ ...documentQueryOptions(tab.id), enabled: ask });
  const gone = ask && isApiError(own.error) && own.error.status === 404;
  const doc = listed ?? (gone ? undefined : (viewOnlyDocument(own.error) ?? own.data));
  const pid = doc?.project_id;
  useEffect(() => {
    if (pid !== undefined) setProject(tab.id, pid);
  }, [pid, tab.id, setProject]);
  return { doc, gone };
}

function TabItem({
  tab,
  compact,
  active,
  dragging,
  dropSide,
  ...drag
}: {
  tab: NoteTab;
  compact: boolean;
  active: boolean;
  dragging: boolean;
  dropSide: "before" | "after" | null;
  onDragStart: (e: DragEvent) => void;
  onDragOver: (e: DragEvent) => void;
  onDrop: (e: DragEvent) => void;
  onDragEnd: () => void;
}) {
  const { close } = useTabs();
  const { doc, gone } = useTabNote(tab);
  const pinned = pinnedTabs(usePreferences().data?.pinned_tabs);
  const iconSize = compact ? "size-3.5" : "size-4";
  const iconOnly = tab.pinned === true && pinned === "icon";
  const project = useProjects().data?.find((p) => p.id === doc?.project_id);
  const collections = useCollections(project?.id ?? 0, {
    enabled: project !== undefined && doc?.collection_id != null,
  });
  const ref = useRef<HTMLLIElement>(null);
  useEffect(() => {
    if (active) ref.current?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [active]);

  const title = gone ? "Unavailable note" : doc ? doc.title || "Untitled" : "…";
  const place =
    doc && project
      ? locationLabel({
          projectName: project.name,
          collectionName: collections.data?.find((c) => c.id === doc.collection_id)?.name ?? null,
          folder: doc.folder,
        })
      : "";
  const tooltip = gone
    ? "This note was archived or deleted, or you no longer have access to it"
    : [title, place].filter(Boolean).join("\n");

  return (
    <ContextMenu>
      <ContextMenuTrigger asChild>
        <li
          ref={ref}
          title={tooltip}
          {...drag}
          onAuxClick={(e) => {
            if (e.button !== 1) return;
            e.preventDefault();
            if (!tab.pinned) close([tab.id]);
          }}
          className={cn(
            "group/tab relative flex shrink-0 items-center border-r",
            compact ? "text-xs" : "text-sm",
            !tab.pinned
              ? compact
                ? "w-32"
                : "w-44"
              : pinned === "short" && (compact ? "max-w-24" : "max-w-32"),
            active
              ? "bg-background text-foreground shadow-[inset_0_2px_0_var(--primary)]"
              : "text-muted-foreground hover:bg-accent hover:text-accent-foreground",
            dragging && "opacity-50",
            dropSide === "before" &&
              "before:absolute before:inset-y-0 before:left-0 before:w-0.5 before:bg-primary",
            dropSide === "after" &&
              "after:absolute after:inset-y-0 after:right-0 after:w-0.5 after:bg-primary",
          )}
        >
          <Link
            {...tabLink(tab)}
            aria-current={active ? "page" : undefined}
            onClick={(e) => {
              // Already here: following the link would drop an open editor.
              if (active) e.preventDefault();
            }}
            onKeyDown={(e) => {
              if (e.key === "Delete" && !tab.pinned) close([tab.id]);
            }}
            className={cn(
              "flex h-full min-w-0 flex-1 items-center outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset",
              compact ? "gap-1" : "gap-1.5",
              compact ? (tab.pinned ? "px-2" : "pl-2") : tab.pinned ? "px-2.5" : "pl-2.5",
            )}
          >
            {gone ? (
              <FileQuestionIcon className={cn(iconSize, "shrink-0")} aria-hidden="true" />
            ) : iconOnly ? (
              // The type icon tells notes apart a little; the pin is its badge.
              <span className="relative">
                <DocTypeIcon type={doc?.type ?? "documentation"} className={iconSize} />
                <PinIcon
                  className="absolute -right-1.5 -bottom-1.5 size-2.5 fill-current"
                  aria-hidden="true"
                />
              </span>
            ) : tab.pinned ? (
              <PinIcon
                className={cn(compact ? "size-3" : "size-3.5", "shrink-0")}
                aria-hidden="true"
              />
            ) : (
              <DocTypeIcon
                type={doc?.type ?? "documentation"}
                className={cn(iconSize, "shrink-0")}
              />
            )}
            <span className={cn(iconOnly ? "sr-only" : "truncate", gone && "line-through")}>
              {title}
              {tab.pinned && <span className="sr-only"> (pinned)</span>}
            </span>
          </Link>
          {!tab.pinned && (
            <button
              type="button"
              aria-label={`Close ${title}`}
              onClick={() => close([tab.id])}
              className={cn(
                "rounded-sm p-0.5 outline-none hover:bg-foreground/10 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring group-hover/tab:opacity-100 pointer-coarse:opacity-100",
                compact ? "mx-0.5" : "mx-1",
                !active && "opacity-0",
              )}
            >
              <XIcon className={compact ? "size-3" : "size-3.5"} />
            </button>
          )}
        </li>
      </ContextMenuTrigger>
      <TabMenu tab={tab} doc={doc} />
    </ContextMenu>
  );
}

function TabMenu({ tab, doc }: { tab: NoteTab; doc: DocumentSummary | undefined }) {
  const { close, pin, move } = useTabs();
  const state = useTabsState();
  const keys = useShortcuts();
  const copyLink = useCopyLink(doc ?? { id: tab.id, project_id: 0, dir: "", slug: "" });
  const index = state.tabs.findIndex((t) => t.id === tab.id);
  const same = (t: NoteTab | undefined) => t !== undefined && t.pinned === tab.pinned;
  const others = closable(state, "others", tab.id);
  const right = closable(state, "right", tab.id);
  const all = closable(state, "all", tab.id);
  const hint = (combo: string) =>
    combo && <ContextMenuShortcut>{formatCombo(combo)}</ContextMenuShortcut>;
  return (
    <ContextMenuContent className="min-w-52">
      <ContextMenuItem onSelect={() => pin(tab.id, !tab.pinned)}>
        {tab.pinned ? <PinOffIcon /> : <PinIcon />}
        {tab.pinned ? "Unpin" : "Pin"}
        {hint(keys.tab_pin)}
      </ContextMenuItem>
      <ContextMenuItem onSelect={() => void copyLink()}>
        <LinkIcon /> Copy link
      </ContextMenuItem>
      <ContextMenuItem
        disabled={!same(state.tabs[index - 1])}
        onSelect={() => move(tab.id, index - 1)}
      >
        Move left
      </ContextMenuItem>
      <ContextMenuItem
        disabled={!same(state.tabs[index + 1])}
        onSelect={() => move(tab.id, index + 1)}
      >
        Move right
      </ContextMenuItem>
      <ContextMenuSeparator />
      <ContextMenuItem onSelect={() => close([tab.id])}>
        <XIcon /> Close {hint(keys.tab_close)}
      </ContextMenuItem>
      <ContextMenuItem disabled={others.length === 0} onSelect={() => close(others, tab)}>
        Close others
      </ContextMenuItem>
      <ContextMenuItem disabled={right.length === 0} onSelect={() => close(right, tab)}>
        Close to the right
      </ContextMenuItem>
      <ContextMenuItem disabled={all.length === 0} onSelect={() => close(all)}>
        Close all
      </ContextMenuItem>
    </ContextMenuContent>
  );
}
