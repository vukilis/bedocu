import { SearchIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { ariaCombo, formatCombo } from "@/lib/shortcuts";
import { useShortcut, useShortcuts } from "@/lib/use-shortcuts";
import { onOpenSearchRequest } from "./open-search";
import { SearchPalette } from "./SearchPalette";

/**
 * The top nav search field: opens the search palette on click or with
 * its shortcut (Ctrl/Cmd+K by default) anywhere in the app. Inside the editor Ctrl/Cmd+K inserts a
 * link instead (Monaco handles the key first, so the event arrives here
 * already handled and is skipped).
 */
export function SearchButton() {
  const [open, setOpen] = useState(false);
  useEffect(() => onOpenSearchRequest(() => setOpen(true)), []);

  const combo = useShortcuts().search;
  useShortcut(combo, (e) => {
    e.preventDefault();
    setOpen(true);
  });

  const shortcut = formatCombo(combo);
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label="Search notes"
        aria-keyshortcuts={ariaCombo(combo)}
        title={shortcut ? `Search notes (${shortcut})` : "Search notes"}
        className="flex h-8 shrink-0 items-center gap-2 rounded-md border bg-muted/40 px-2 text-muted-foreground text-sm outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring md:w-56 lg:w-72"
      >
        <SearchIcon className="size-4 shrink-0" />
        <span className="hidden flex-1 text-left md:inline">Search…</span>
        {shortcut && (
          <kbd className="hidden rounded border bg-background px-1.5 py-0.5 font-sans text-[10px] md:inline">
            {shortcut}
          </kbd>
        )}
      </button>
      <SearchPalette open={open} onOpenChange={setOpen} />
    </>
  );
}
