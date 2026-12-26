import { ChevronRightIcon } from "lucide-react";
import { Fragment, type ReactNode, useState } from "react";
import { CopyButton } from "./CopyButton";

// Building blocks of the API docs page (guide and endpoint reference).

/** Text with `code` spans, the only Markdown the API description uses. */
export function InlineCode({ text }: { text: string }) {
  return text.split("`").map((part, i) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: the parts never move
    <Fragment key={i}>{i % 2 === 1 ? <Code>{part}</Code> : part}</Fragment>
  ));
}

export function Code({ children }: { children: ReactNode }) {
  return (
    <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em] text-foreground [overflow-wrap:anywhere]">
      {children}
    </code>
  );
}

/** A command or JSON with a copy button. Long lines wrap: no sideways scrolling. */
export function CodeBlock({ code, label }: { code: string; label: string }) {
  return (
    <div className="flex items-start gap-1 rounded-md border bg-muted/40 pr-1 pl-3">
      <pre className="min-w-0 flex-1 whitespace-pre-wrap py-2.5 font-mono text-xs leading-relaxed [overflow-wrap:anywhere]">
        {code}
      </pre>
      <div className="py-1">
        <CopyButton text={code} label={label} />
      </div>
    </div>
  );
}

/**
 * A row that opens on a click, Enter or Space. The content is rendered while
 * it is open only.
 */
export function Disclosure({
  title,
  defaultOpen = false,
  children,
}: {
  title: ReactNode;
  defaultOpen?: boolean;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <details open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="flex cursor-pointer select-none list-none items-start gap-2 rounded-md px-3 py-2.5 outline-none hover:bg-accent/50 focus-visible:ring-[3px] focus-visible:ring-ring/50 [&::-webkit-details-marker]:hidden">
        <ChevronRightIcon
          aria-hidden="true"
          className={`mt-0.5 size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none ${open ? "rotate-90" : ""}`}
        />
        <div className="min-w-0 flex-1">{title}</div>
      </summary>
      {open && children}
    </details>
  );
}
