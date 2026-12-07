import { SearchIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { SearchPalette } from "./SearchPalette";

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);

/**
 * The top nav search field: opens the search palette on click or with
 * Ctrl/Cmd+K anywhere in the app. Inside the editor Ctrl/Cmd+K inserts a
 * link instead (Monaco handles the key first, so the event arrives here
 * already handled and is skipped).
 */
export function SearchButton() {
  const [open, setOpen] = useState(false);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.defaultPrevented || e.repeat || e.altKey || e.shiftKey) return;
      if (!(isMac ? e.metaKey : e.ctrlKey) || e.key.toLowerCase() !== "k") return;
      e.preventDefault();
      setOpen(true);
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const shortcut = isMac ? "⌘K" : "Ctrl K";
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label="Search notes"
        aria-keyshortcuts={isMac ? "Meta+K" : "Control+K"}
        title={`Search notes (${isMac ? "⌘" : "Ctrl+"}K)`}
        className="flex h-8 shrink-0 items-center gap-2 rounded-md border bg-muted/40 px-2 text-muted-foreground text-sm outline-none transition-colors hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring md:w-56 lg:w-72"
      >
        <SearchIcon className="size-4 shrink-0" />
        <span className="hidden flex-1 text-left md:inline">Search…</span>
        <kbd className="hidden rounded border bg-background px-1.5 py-0.5 font-sans text-[10px] md:inline">
          {shortcut}
        </kbd>
      </button>
      <SearchPalette open={open} onOpenChange={setOpen} />
    </>
  );
}
