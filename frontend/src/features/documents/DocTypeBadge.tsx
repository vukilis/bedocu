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
export function DocTypeBadge({
  type,
  className,
  labelClassName,
}: {
  type: DocType | undefined;
  className?: string;
  /** Classes of the label, e.g. to hide it in a narrow header (the icon stays, the label goes to the title). */
  labelClassName?: string;
}) {
  if (!type || type === "documentation") return null;
  const { Icon, label } = docTypeInfo(type);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 rounded-md border px-1.5 py-0.5 text-muted-foreground text-xs",
        className,
      )}
      title={labelClassName ? label : undefined}
    >
      <Icon className="size-3.5" aria-hidden="true" />
      {labelClassName ? <span className={labelClassName}>{label}</span> : label}
    </span>
  );
}
