import { HashIcon, LoaderIcon, SearchIcon } from "lucide-react";
import { type KeyboardEvent, type MouseEvent, useEffect, useId, useRef, useState } from "react";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { DOC_TYPES } from "@/features/documents/doc-types";
import { useOpenNote } from "@/features/documents/split-nav";
import { useTabs } from "@/features/tabs/store";
import { splitSearchTags } from "@/features/tags/parse";
import { suggestTags, tagSuggestTerm } from "@/features/tags/tree";
import { apiErrorMessage } from "@/lib/api/errors";
import { SEARCH_LIMIT, useSearch } from "@/lib/api/search";
import { useTagDocuments, useTags } from "@/lib/api/tags";
import type { DocType, SearchHit, SnippetPart, TagCount } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { cn } from "@/lib/utils";
import { highlightTitle } from "./highlight";

/** Delay between the last keystroke and the search request. */
export const SEARCH_DEBOUNCE_MS = 200;

/** Tag suggestions while a "#word" is typed, and for a plain word. */
const TAG_SUGGESTIONS_HASH = 6;
const TAG_SUGGESTIONS_WORD = 3;

/** A row of the result list: a matching tag or a note. */
type Option = { kind: "tag"; tag: TagCount } | { kind: "hit"; hit: SearchHit };

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(t);
  }, [value, ms]);
  return v;
}

/** Text parts with the query hits highlighted (plain text, no HTML). */
function Marked({ parts }: { parts: SnippetPart[] }) {
  // Keys: each part's character offset in the text (stable, unique).
  let at = 0;
  return parts.map((p) => {
    const key = at;
    at += p.text.length + 1;
    return p.match ? (
      <mark key={key} className="rounded-xs bg-yellow-200/70 text-foreground dark:bg-yellow-500/30">
        {p.text}
      </mark>
    ) : (
      <span key={key}>{p.text}</span>
    );
  });
}

/** Excerpt with the query hits highlighted by the server. */
function Snippet({ hit }: { hit: SearchHit }) {
  if (hit.snippet.length === 0) return null;
  return (
    <p className="line-clamp-2 text-muted-foreground text-xs">
      <Marked parts={hit.snippet} />
    </p>
  );
}

/** Note type filter of the search: All, or one type (toggle buttons). */
function TypeChips({
  value,
  onChange,
}: {
  value: DocType | undefined;
  onChange: (type: DocType | undefined) => void;
}) {
  const chip = (active: boolean) =>
    cn(
      "inline-flex h-6 items-center gap-1 rounded-full border px-2 text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring",
      active
        ? "border-primary bg-primary text-primary-foreground"
        : "text-muted-foreground hover:bg-accent hover:text-accent-foreground",
    );
  return (
    <fieldset className="flex flex-wrap items-center gap-1.5 border-b px-3 py-2">
      <legend className="sr-only">Note type</legend>
      <button
        type="button"
        aria-pressed={value === undefined}
        className={chip(value === undefined)}
        onClick={() => onChange(undefined)}
      >
        All
      </button>
      {DOC_TYPES.map(({ type, label, Icon }) => (
        <button
          key={type}
          type="button"
          aria-pressed={value === type}
          className={chip(value === type)}
          onClick={() => onChange(value === type ? undefined : type)}
        >
          <Icon className="size-3" aria-hidden="true" />
          {label}
        </button>
      ))}
    </fieldset>
  );
}

/**
 * Full-text search dialog (top nav search field, Ctrl/Cmd+K). Searches as
 * you type (debounced), ↑/↓ move through the results, Enter opens the note.
 */
export function SearchPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const openNote = useOpenNote();
  const tabs = useTabs();
  const [q, setQ] = useState("");
  const debounced = useDebounced(q, SEARCH_DEBOUNCE_MS);
  const [type, setType] = useState<DocType | undefined>();
  // "#tag" words filter by tag; only tags and no words list the tag's notes
  // (search needs words).
  const parsed = splitSearchTags(debounced);
  const tagOnly = parsed.q === "" && parsed.tag !== "";
  const textSearch = useSearch(open ? parsed.q : "", 0, type, parsed.tag);
  const tagSearch = useTagDocuments(parsed.tag, type ?? null, { enabled: open && tagOnly });
  const search = tagOnly ? tagSearch : textSearch;
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listId = useId();
  const optionId = (i: number) => `${listId}-${i}`;

  const query = q.trim();
  const results: SearchHit[] = tagOnly
    ? (tagSearch.data?.pages.flatMap((p) => p.items ?? []) ?? [])
        .slice(0, SEARCH_LIMIT)
        .map((d) => ({ ...d, snippet: [] }))
    : (textSearch.data?.items ?? []);
  const hits = query !== "" && debounced.trim() !== "" ? results : [];
  const settled = debounced === q && !search.isFetching;

  // Tags matching the word being typed (filtered on the client from the
  // cached tag list): first while it is a "#word", after the notes for a
  // plain word. Picking one turns the word into a "#tag" filter.
  const tagList = useTags(type ?? null, { enabled: open });
  const term = tagSuggestTerm(q);
  const tagHits =
    term && tagList.data
      ? suggestTags(
          tagList.data,
          term.term,
          term.hash ? TAG_SUGGESTIONS_HASH : TAG_SUGGESTIONS_WORD,
          term.hash ? parsed.tag : "",
        )
      : [];
  const tagOptions: Option[] = tagHits.map((tag) => ({ kind: "tag", tag }));
  const hitOptions: Option[] = hits.map((hit) => ({ kind: "hit", hit }));
  const options = term?.hash ? [...tagOptions, ...hitOptions] : [...hitOptions, ...tagOptions];

  // biome-ignore lint/correctness/useExhaustiveDependencies: new results → back to the first one
  useEffect(() => setActive(0), [textSearch.data, tagSearch.data, tagOnly, tagHits.length]);

  useEffect(() => {
    document.getElementById(optionId(active))?.scrollIntoView({ block: "nearest" });
  });

  /** `newTab`: Ctrl/Cmd+Enter, Ctrl/Cmd+click or a middle click. */
  function pick(opt: Option | undefined, newTab = false) {
    if (!opt) return;
    if (opt.kind === "tag") {
      const at = term?.start ?? q.length;
      setQ(`${q.slice(0, at)}#${opt.tag.tag} `);
      inputRef.current?.focus();
      return;
    }
    onOpenChange(false);
    if (newTab) {
      tabs.open(opt.hit.id, true);
      return;
    }
    // While split view is open, the note goes into the selected pane.
    openNote(opt.hit.id);
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    const last = options.length - 1;
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        setActive((i) => (i >= last ? 0 : i + 1));
        break;
      case "ArrowUp":
        e.preventDefault();
        setActive((i) => (i <= 0 ? Math.max(last, 0) : i - 1));
        break;
      case "Home":
      case "End":
        if (!e.ctrlKey) return;
        e.preventDefault();
        setActive(e.key === "Home" ? 0 : Math.max(last, 0));
        break;
      case "Enter":
        e.preventDefault();
        pick(options[active], e.ctrlKey || e.metaKey);
        break;
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o);
        if (!o) {
          setQ("");
          setType(undefined);
        }
      }}
    >
      <DialogContent
        showCloseButton={false}
        className="top-[12%] translate-y-0 gap-0 overflow-hidden p-0 sm:max-w-xl"
      >
        <DialogTitle className="sr-only">Search notes</DialogTitle>
        <DialogDescription className="sr-only">
          Type to search titles and text of the notes you can read; a #tag word filters by tag. Use
          the arrow keys to pick a result and Enter to open it.
        </DialogDescription>
        <div className="flex items-center gap-2 border-b px-3">
          {search.isFetching ? (
            <LoaderIcon className="size-4 shrink-0 animate-spin text-muted-foreground" />
          ) : (
            <SearchIcon className="size-4 shrink-0 text-muted-foreground" />
          )}
          <input
            ref={inputRef}
            autoFocus
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder="Search notes…"
            aria-label="Search notes"
            role="combobox"
            aria-expanded={options.length > 0}
            aria-controls={listId}
            aria-activedescendant={options.length > 0 ? optionId(active) : undefined}
            aria-autocomplete="list"
            maxLength={200}
            spellCheck={false}
            className="h-12 min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
          />
          <kbd className="hidden rounded border px-1.5 py-0.5 text-[10px] text-muted-foreground sm:block">
            Esc
          </kbd>
        </div>
        <TypeChips value={type} onChange={setType} />
        <div
          id={listId}
          role="listbox"
          aria-label="Search results"
          className="max-h-[min(60vh,28rem)] overflow-y-auto p-1"
        >
          {query === "" ? (
            <p className="px-3 py-6 text-center text-muted-foreground text-sm">
              Search titles, text and #tags
            </p>
          ) : search.isError && tagOptions.length === 0 ? (
            <p role="alert" className="px-3 py-6 text-center text-destructive text-sm">
              {apiErrorMessage(search.error, "Search failed.")}
            </p>
          ) : options.length === 0 ? (
            <p className="px-3 py-6 text-center text-muted-foreground text-sm">
              {settled ? "No notes found." : "Searching…"}
            </p>
          ) : (
            options.map((opt, i) => {
              const rowProps = {
                id: optionId(i),
                role: "option",
                "aria-selected": i === active,
                tabIndex: -1,
                onMouseMove: () => setActive(i),
                onClick: (e: MouseEvent) => pick(opt, e.ctrlKey || e.metaKey),
                onAuxClick: (e: MouseEvent) => {
                  if (e.button === 1) pick(opt, true);
                },
                onKeyDown: () => {},
                className: cn(
                  "flex cursor-pointer gap-2 rounded-md px-3 py-2",
                  i === active && "bg-accent text-accent-foreground",
                ),
              } as const;
              if (opt.kind === "tag") {
                return (
                  <div key={`tag:${opt.tag.tag}`} {...rowProps}>
                    <HashIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                    <span className="min-w-0 flex-1 truncate font-medium text-sm">
                      {opt.tag.tag}
                    </span>
                    <span className="shrink-0 text-muted-foreground text-xs">
                      {opt.tag.count} {opt.tag.count === 1 ? "note" : "notes"}
                    </span>
                  </div>
                );
              }
              const hit = opt.hit;
              return (
                <div key={hit.id} {...rowProps}>
                  <DocTypeIcon type={hit.type} className="mt-0.5 size-4 text-muted-foreground" />
                  <div className="flex min-w-0 flex-col gap-0.5">
                    <span className="truncate font-medium text-sm">
                      {hit.title ? (
                        <Marked parts={highlightTitle(hit.title, parsed.q)} />
                      ) : (
                        "Untitled"
                      )}
                    </span>
                    <span className="truncate text-muted-foreground text-xs">
                      {locationLabel({
                        projectName: hit.project_name,
                        collectionName: hit.collection_name,
                        folder: hit.folder,
                      })}
                    </span>
                    <Snippet hit={hit} />
                  </div>
                </div>
              );
            })
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
