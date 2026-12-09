import { useDeferredValue, useMemo } from "react";
import { documentStats } from "@/features/editor/stats";
import { cn } from "@/lib/utils";

const nf = new Intl.NumberFormat();

function plural(n: number, one: string, many: string): string {
  return `${nf.format(n)} ${n === 1 ? one : many}`;
}

/**
 * "120 words · 640 characters · 5 paragraphs · 1 min read" for the footer of a
 * note; on small screens "640 chars · 1 min" (the full line is the tooltip).
 */
export function DocumentStats({ content, className }: { content: string; className?: string }) {
  // Deferred so typing in a long note never waits on the count.
  const deferred = useDeferredValue(content);
  const s = useMemo(() => documentStats(deferred), [deferred]);
  const words = plural(s.words, "word", "words");
  const chars = plural(s.characters, "character", "characters");
  const paragraphs = plural(s.paragraphs, "paragraph", "paragraphs");
  return (
    <span
      className={cn("shrink-0 whitespace-nowrap tabular-nums", className)}
      title={`${words} · ${chars} · ${paragraphs} · ${s.minutes} min read`}
    >
      <span className="hidden sm:inline">
        {words} · {chars} · {paragraphs} · {s.minutes} min read
      </span>
      <span className="sm:hidden">
        {plural(s.characters, "char", "chars")} · {s.minutes} min
      </span>
    </span>
  );
}
