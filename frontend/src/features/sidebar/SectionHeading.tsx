// Title row of a notes sidebar section that is always open (Projects,
// Tags); same look as the Calendar and Templates headers, without the
// chevron. Icons are passed in by subpath import (entry graph).
import type { ComponentType, ReactNode } from "react";

export function SectionHeading({
  id,
  icon: Icon,
  title,
  children,
}: {
  id: string;
  icon: ComponentType<{ className?: string; "aria-hidden"?: boolean | "true" }>;
  title: string;
  /** Buttons on the right. */
  children?: ReactNode;
}) {
  return (
    <div className="flex h-(--sidebar-head) items-center gap-1.5 pr-1 pl-1.5">
      <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <h2 id={id} className="min-w-0 flex-1 truncate font-medium text-sm">
        {title}
      </h2>
      {children}
    </div>
  );
}
