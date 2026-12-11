import { useNavigate } from "@tanstack/react-router";
import { FileTextIcon, LoaderIcon, SearchIcon } from "lucide-react";
import { type KeyboardEvent, useEffect, useId, useState } from "react";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { apiErrorMessage } from "@/lib/api/errors";
import { useSearch } from "@/lib/api/search";
import type { SearchHit, SnippetPart } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { cn } from "@/lib/utils";
import { highlightTitle } from "./highlight";

/** Delay between the last keystroke and the search request. */
export const SEARCH_DEBOUNCE_MS = 200;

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
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const debounced = useDebounced(q, SEARCH_DEBOUNCE_MS);
  const search = useSearch(open ? debounced : "");
  const [active, setActive] = useState(0);
  const listId = useId();
  const optionId = (i: number) => `${listId}-${i}`;

  const query = q.trim();
  const hits = query !== "" && debounced.trim() !== "" ? (search.data?.items ?? []) : [];
  const settled = debounced === q && !search.isFetching;

  // biome-ignore lint/correctness/useExhaustiveDependencies: new results → back to the first one
  useEffect(() => setActive(0), [search.data]);

  useEffect(() => {
    document.getElementById(optionId(active))?.scrollIntoView({ block: "nearest" });
  });

  function openHit(hit: SearchHit | undefined) {
    if (!hit) return;
    onOpenChange(false);
    void navigate({ to: "/d/$docId", params: { docId: String(hit.id) } });
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.nativeEvent.isComposing) return;
    const last = hits.length - 1;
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
        openHit(hits[active]);
        break;
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o);
        if (!o) setQ("");
      }}
    >
      <DialogContent
        showCloseButton={false}
        className="top-[12%] translate-y-0 gap-0 overflow-hidden p-0 sm:max-w-xl"
      >
        <DialogTitle className="sr-only">Search notes</DialogTitle>
        <DialogDescription className="sr-only">
          Type to search titles and text of the notes you can read. Use the arrow keys to pick a
          result and Enter to open it.
        </DialogDescription>
        <div className="flex items-center gap-2 border-b px-3">
          {search.isFetching ? (
            <LoaderIcon className="size-4 shrink-0 animate-spin text-muted-foreground" />
          ) : (
            <SearchIcon className="size-4 shrink-0 text-muted-foreground" />
          )}
          <input
            autoFocus
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder="Search notes…"
            aria-label="Search notes"
            role="combobox"
            aria-expanded={hits.length > 0}
            aria-controls={listId}
            aria-activedescendant={hits.length > 0 ? optionId(active) : undefined}
            aria-autocomplete="list"
            maxLength={200}
            spellCheck={false}
            className="h-12 min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
          />
          <kbd className="hidden rounded border px-1.5 py-0.5 text-[10px] text-muted-foreground sm:block">
            Esc
          </kbd>
        </div>
        <div
          id={listId}
          role="listbox"
          aria-label="Search results"
          className="max-h-[min(60vh,28rem)] overflow-y-auto p-1"
        >
          {query === "" ? (
            <p className="px-3 py-6 text-center text-muted-foreground text-sm">
              Search titles and text
            </p>
          ) : search.isError ? (
            <p role="alert" className="px-3 py-6 text-center text-destructive text-sm">
              {apiErrorMessage(search.error, "Search failed.")}
            </p>
          ) : hits.length === 0 ? (
            <p className="px-3 py-6 text-center text-muted-foreground text-sm">
              {settled ? "No notes found." : "Searching…"}
            </p>
          ) : (
            hits.map((hit, i) => (
              <div
                key={hit.id}
                id={optionId(i)}
                role="option"
                aria-selected={i === active}
                tabIndex={-1}
                onMouseMove={() => setActive(i)}
                onClick={() => openHit(hit)}
                onKeyDown={() => {}}
                className={cn(
                  "flex cursor-pointer gap-2 rounded-md px-3 py-2",
                  i === active && "bg-accent text-accent-foreground",
                )}
              >
                <FileTextIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                <div className="flex min-w-0 flex-col gap-0.5">
                  <span className="truncate font-medium text-sm">
                    {hit.title ? (
                      <Marked parts={highlightTitle(hit.title, debounced)} />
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
            ))
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
