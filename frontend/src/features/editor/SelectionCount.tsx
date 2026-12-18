// "12 words · 68 characters selected" in the editor footer. The count lives in
// a tiny store so a selection change re-renders only this span, not the editor.
import { useState, useSyncExternalStore } from "react";
import { cn } from "@/lib/utils";
import type { SelectionStats } from "./stats";

export interface SelectionStore {
  set: (stats: SelectionStats | null) => void;
  get: () => SelectionStats | null;
  subscribe: (fn: () => void) => () => void;
}

function createSelectionStore(): SelectionStore {
  let value: SelectionStats | null = null;
  const listeners = new Set<() => void>();
  return {
    set: (stats) => {
      if (stats === value) return;
      if (stats && value && stats.words === value.words && stats.characters === value.characters) {
        return;
      }
      value = stats;
      for (const fn of listeners) fn();
    },
    get: () => value,
    subscribe: (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}

/** One store per editor; pass `store.set` to MarkdownEditor's onSelectionStats. */
export function useSelectionStore(): SelectionStore {
  const [store] = useState(createSelectionStore);
  return store;
}

const nf = new Intl.NumberFormat();

function plural(n: number, one: string, many: string): string {
  return `${nf.format(n)} ${n === 1 ? one : many}`;
}

/** The selection's count; nothing while the selection is empty. */
export function SelectionCount({
  store,
  className,
}: {
  store: SelectionStore;
  className?: string;
}) {
  const s = useSyncExternalStore(store.subscribe, store.get);
  if (!s) return null;
  const words = plural(s.words, "word", "words");
  const chars = plural(s.characters, "character", "characters");
  return (
    <span
      className={cn(
        "shrink-0 whitespace-nowrap font-medium text-foreground tabular-nums",
        className,
      )}
      title={`${words} · ${chars} selected`}
    >
      <span className="hidden sm:inline">
        {words} · {chars} selected
      </span>
      <span className="sm:hidden">{plural(s.characters, "char", "chars")} sel.</span>
    </span>
  );
}
