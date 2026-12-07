import { type KeyboardEvent, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { apiErrorMessage } from "@/lib/api/errors";
import { cn } from "@/lib/utils";

interface InlineRenameProps {
  /** Current name; the input starts with it selected. */
  initial: string;
  /** Accessible name of the input, e.g. "Rename category Docs". */
  label: string;
  maxLength?: number;
  /** Toast text when the error carries no message of its own. */
  errorText: string;
  /** Saves the new (trimmed, changed) name; a rejection keeps or ends editing, see onDone. */
  onCommit: (name: string) => Promise<unknown>;
  /**
   * Leaves edit mode: after a save, Escape, an unchanged name, or a failed
   * save on blur. byKeyboard: Enter/Escape (focus can go back to the row);
   * false when focus already moved elsewhere.
   */
  onDone: (byKeyboard: boolean) => void;
  className?: string;
}

/**
 * An input that replaces a sidebar row's name while it is renamed. Enter or
 * leaving the field saves, Escape cancels. A failed save shows a toast; after
 * Enter the field stays open to fix the name, after a blur it closes.
 */
export function InlineRename({
  initial,
  label,
  maxLength,
  errorText,
  onCommit,
  onDone,
  className,
}: InlineRenameProps) {
  const [value, setValue] = useState(initial);
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLInputElement>(null);
  // Refs, not state: blur can fire right after Enter, before a re-render.
  const inFlight = useRef(false);
  const finished = useRef(false);

  useEffect(() => {
    ref.current?.focus();
    ref.current?.select();
  }, []);

  function finish(byKeyboard: boolean) {
    if (finished.current) return;
    finished.current = true;
    onDone(byKeyboard);
  }

  async function commit(byKeyboard: boolean) {
    if (finished.current || inFlight.current) return;
    const name = value.trim();
    if (!name || name === initial) return finish(byKeyboard);
    inFlight.current = true;
    setBusy(true);
    try {
      await onCommit(name);
      finish(byKeyboard);
    } catch (err) {
      toast.error(apiErrorMessage(err, errorText));
      if (!byKeyboard) return finish(false);
      ref.current?.focus();
      ref.current?.select();
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    // Keep typing away from row and app shortcuts (e.g. E opens the editor).
    e.stopPropagation();
    if (e.key === "Enter") {
      e.preventDefault();
      void commit(true);
    } else if (e.key === "Escape") {
      e.preventDefault();
      finish(true);
    }
  }

  return (
    <input
      ref={ref}
      value={value}
      aria-label={label}
      maxLength={maxLength}
      // readOnly, not disabled: disabling a focused input can drop focus silently.
      readOnly={busy}
      aria-busy={busy || undefined}
      spellCheck={false}
      autoComplete="off"
      onChange={(e) => setValue(e.target.value)}
      onKeyDown={onKeyDown}
      onBlur={() => void commit(false)}
      onClick={(e) => e.stopPropagation()}
      className={cn(
        "h-6 w-full min-w-0 rounded-sm border border-sidebar-ring bg-background px-1.5 text-foreground outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring/50 aria-busy:opacity-70",
        className,
      )}
    />
  );
}
