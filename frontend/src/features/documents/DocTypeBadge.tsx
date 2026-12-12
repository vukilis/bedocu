import type { DocType } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { docTypeInfo } from "./doc-types";

/** A note type's icon with its label as tooltip (and for screen readers, unless it's the default type). */
export function DocTypeIcon({
  type,
  className,
}: {
  type: DocType | undefined;
  className?: string;
}) {
  const { Icon, label } = docTypeInfo(type);
  return (
    <span title={label} className="inline-flex shrink-0">
      <Icon className={cn("size-3.5", className)} aria-hidden="true" />
      {type && type !== "documentation" && <span className="sr-only">{label}, </span>}
    </span>
  );
}

/** The type of a non-documentation note, as a small labelled chip (read view header). */
export function DocTypeBadge({ type }: { type: DocType | undefined }) {
  if (!type || type === "documentation") return null;
  const { Icon, label } = docTypeInfo(type);
  return (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-md border px-1.5 py-0.5 text-muted-foreground text-xs">
      <Icon className="size-3.5" aria-hidden="true" />
      {label}
    </span>
  );
}
