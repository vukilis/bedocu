// The sidebar's Tags panel (v7.0.0): replaces the project tree while the
// header's "#" button is pressed. Tags are flat ("/" is part of a name,
// decided 2026-12-19), shown as a tree (one row per tag) or a grid (tiles
// sized to the tag name, wrapping, with the note count inside), sorted by
// name or note count; view and order are kept in localStorage. A click on a
// tag opens /tags on it, which lists its notes. Lazy-loaded from
// AppSidebar. Default export for React.lazy.
import { Link, useRouterState } from "@tanstack/react-router";
import {
  ArrowDownAZIcon,
  ArrowDownWideNarrowIcon,
  ArrowDownZAIcon,
  ArrowUpNarrowWideIcon,
  HashIcon,
  LayoutGridIcon,
  ListTreeIcon,
  LoaderIcon,
} from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { apiErrorMessage } from "@/lib/api/errors";
import { useTags } from "@/lib/api/tags";
import type { DocType, TagCount } from "@/lib/api/types";
import { loadJSON, saveJSON } from "@/lib/storage";
import { cn } from "@/lib/utils";
import { SectionHeading } from "./SectionHeading";

type TagsView = "tree" | "grid";

const VIEW_KEY = "sidebar-tags-view";
const SORT_KEY = "sidebar-tags-sort";

/** By name (A–Z / Z–A) or by note count (most / fewest first); ties by name. */
interface TagsSort {
  by: "name" | "count";
  desc: boolean;
}

const DEFAULT_SORT: TagsSort = { by: "name", desc: false };

function loadSort(): TagsSort {
  const v = loadJSON(SORT_KEY) as Partial<TagsSort> | null;
  if (!v || (v.by !== "name" && v.by !== "count")) return DEFAULT_SORT;
  return { by: v.by, desc: v.desc === true };
}

function sortTags(items: readonly TagCount[], sort: TagsSort): TagCount[] {
  const byName = (a: TagCount, b: TagCount) => (a.tag < b.tag ? -1 : a.tag > b.tag ? 1 : 0);
  const out = [...items];
  if (sort.by === "name") out.sort((a, b) => (sort.desc ? byName(b, a) : byName(a, b)));
  else out.sort((a, b) => (sort.desc ? b.count - a.count : a.count - b.count) || byName(a, b));
  return out;
}

const rowClass =
  "flex h-(--sidebar-row) min-w-0 items-center gap-1.5 rounded-md px-1.5 text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring";

const tileClass =
  "group/tag flex max-w-full items-center gap-1 rounded-md border bg-sidebar py-0.5 pr-0.5 pl-1.5 outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring";

const viewButton =
  "text-muted-foreground hover:bg-sidebar-border hover:text-sidebar-foreground aria-pressed:bg-sidebar-accent aria-pressed:text-sidebar-accent-foreground dark:hover:bg-sidebar-border";

export default function TagsPanel({ typeFilter }: { typeFilter: DocType | null }) {
  const headingId = useId();
  const tags = useTags(typeFilter);
  const listRef = useRef<HTMLUListElement>(null);
  const [view, setView] = useState<TagsView>(() =>
    loadJSON(VIEW_KEY) === "grid" ? "grid" : "tree",
  );
  useEffect(() => saveJSON(VIEW_KEY, view), [view]);
  const [sort, setSort] = useState<TagsSort>(loadSort);
  useEffect(() => saveJSON(SORT_KEY, sort), [sort]);
  // A click on the active order flips its direction; another order starts
  // with its natural one (names A–Z, most notes first).
  const sortBy = (by: TagsSort["by"]) =>
    setSort((s) => (s.by === by ? { by, desc: !s.desc } : { by, desc: by === "count" }));
  // The tag /tags shows, highlighted here.
  const active = useRouterState({
    select: (s) =>
      s.location.pathname === "/tags"
        ? String((s.location.search as { tag?: string }).tag ?? "")
        : "",
  });

  const items = useMemo(() => sortTags(tags.data ?? [], sort), [tags.data, sort]);
  const typeSearch = typeFilter ? { type: typeFilter } : {};

  // Keep the active tag in view.
  // biome-ignore lint/correctness/useExhaustiveDependencies: tags.data and view are triggers (the row appears)
  useEffect(() => {
    if (!active) return;
    listRef.current
      ?.querySelector<HTMLElement>(`[data-tag-row="${CSS.escape(active)}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [active, tags.data, view, sort]);

  return (
    <nav aria-labelledby={headingId} className="px-2 py-2">
      <SectionHeading id={headingId} icon={HashIcon} title="Tags">
        <Button
          variant="ghost"
          size="icon-xs"
          className={viewButton}
          aria-pressed={sort.by === "name"}
          aria-label={sort.by === "name" && sort.desc ? "Sort by name, Z–A" : "Sort by name, A–Z"}
          title={
            sort.by === "name"
              ? `By name, ${sort.desc ? "Z–A" : "A–Z"} (click to reverse)`
              : "Sort by name"
          }
          onClick={() => sortBy("name")}
        >
          {sort.by === "name" && sort.desc ? <ArrowDownZAIcon /> : <ArrowDownAZIcon />}
        </Button>
        <Button
          variant="ghost"
          size="icon-xs"
          className={viewButton}
          aria-pressed={sort.by === "count"}
          aria-label={
            sort.by === "count" && !sort.desc
              ? "Sort by notes, fewest first"
              : "Sort by notes, most first"
          }
          title={
            sort.by === "count"
              ? `By notes, ${sort.desc ? "most" : "fewest"} first (click to reverse)`
              : "Sort by number of notes"
          }
          onClick={() => sortBy("count")}
        >
          {sort.by === "count" && !sort.desc ? (
            <ArrowUpNarrowWideIcon />
          ) : (
            <ArrowDownWideNarrowIcon />
          )}
        </Button>
        <span aria-hidden="true" className="mx-0.5 h-4 w-px bg-sidebar-border" />
        <Button
          variant="ghost"
          size="icon-xs"
          className={viewButton}
          aria-pressed={view === "tree"}
          aria-label="Tree view"
          title="Tree view"
          onClick={() => setView("tree")}
        >
          <ListTreeIcon />
        </Button>
        <Button
          variant="ghost"
          size="icon-xs"
          className={viewButton}
          aria-pressed={view === "grid"}
          aria-label="Grid view"
          title="Grid view"
          onClick={() => setView("grid")}
        >
          <LayoutGridIcon />
        </Button>
      </SectionHeading>
      {tags.isPending ? (
        <p className="flex items-center gap-2 px-2 py-1 text-muted-foreground text-sm">
          <LoaderIcon className="size-4 animate-spin" aria-hidden="true" /> Loading tags…
        </p>
      ) : tags.isError ? (
        <p role="alert" className="px-2 py-1 text-destructive text-sm">
          {apiErrorMessage(tags.error, "Could not load the tags.")}
        </p>
      ) : items.length === 0 ? (
        <p className="px-2 py-1 text-muted-foreground text-sm">
          No tags yet — write #tag in a note.
        </p>
      ) : (
        <ul
          ref={listRef}
          className={cn(
            "mt-0.5",
            view === "grid" ? "flex flex-wrap gap-1" : "flex flex-col gap-(--sidebar-gap)",
          )}
        >
          {items.map((t) => (
            <li key={t.tag} className="min-w-0 max-w-full">
              <TagLink
                item={t}
                view={view}
                active={t.tag === active}
                search={{ tag: t.tag, ...typeSearch }}
              />
            </li>
          ))}
        </ul>
      )}
    </nav>
  );
}

function TagLink({
  item,
  view,
  active,
  search,
}: {
  item: TagCount;
  view: TagsView;
  active: boolean;
  search: { tag: string; type?: DocType };
}) {
  if (view === "grid") {
    const notes = item.count === 1 ? "note" : "notes";
    return (
      <Link
        to="/tags"
        search={search}
        data-tag-row={item.tag}
        aria-current={active ? "page" : undefined}
        title={`#${item.tag} · ${item.count} ${notes}`}
        className={cn(
          tileClass,
          active && "border-sidebar-ring bg-sidebar-accent text-sidebar-accent-foreground",
        )}
      >
        <span className="min-w-0 truncate font-medium text-xs leading-5">{item.tag}</span>
        <span
          aria-hidden="true"
          className={cn(
            "min-w-5 shrink-0 rounded-full px-1.5 text-center font-semibold text-[0.7rem] leading-4 tabular-nums transition-colors",
            active
              ? "bg-sidebar-primary/15 text-sidebar-primary"
              : "bg-foreground/[0.07] text-muted-foreground group-hover/tag:bg-foreground/10 group-hover/tag:text-sidebar-foreground",
          )}
        >
          {item.count > 99 ? "99+" : item.count}
        </span>
      </Link>
    );
  }
  return (
    <Link
      to="/tags"
      search={search}
      data-tag-row={item.tag}
      aria-current={active ? "page" : undefined}
      title={`Notes tagged #${item.tag}`}
      className={cn(
        rowClass,
        active && "bg-sidebar-accent font-medium text-sidebar-accent-foreground",
      )}
    >
      <HashIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <span className="truncate">{item.tag}</span>
      <span className="ml-auto shrink-0 text-muted-foreground text-xs tabular-nums">
        {item.count}
      </span>
    </Link>
  );
}
