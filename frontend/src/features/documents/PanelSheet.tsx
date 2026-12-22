// Bottom sheet that replaces a header icon's dropdown or popover on phones
// (below md): a small menu anchored to a 32 px icon is hard to read and to
// tap there, so the same content opens as a panel from the bottom edge, with
// a grab handle, a title and touch-sized rows. Same look as the table of
// contents sheet (TableOfContents.tsx).
import type { ComponentProps, ReactNode } from "react";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { cn } from "@/lib/utils";

export function PanelSheet({
  open,
  onOpenChange,
  title,
  description,
  children,
  className,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  /** Shown under the title; screen readers only when absent. */
  description?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="bottom"
        showCloseButton={false}
        className={cn(
          "max-h-[80dvh] gap-0 rounded-t-2xl pb-[max(0.5rem,env(safe-area-inset-bottom))]",
          className,
        )}
      >
        <div className="mx-auto mt-2.5 mb-1 h-1 w-10 shrink-0 rounded-full bg-muted-foreground/30" />
        <div className="border-b px-4 pt-1 pb-3">
          <SheetTitle className="font-semibold text-sm leading-tight">{title}</SheetTitle>
          <SheetDescription className={description ? "text-muted-foreground text-xs" : "sr-only"}>
            {description ?? title}
          </SheetDescription>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto p-2">{children}</div>
      </SheetContent>
    </Sheet>
  );
}

/** A touch-sized action row of a PanelSheet (the sheet's counterpart of a menu item). */
export function PanelAction({
  icon,
  children,
  trailing,
  destructive,
  className,
  ...props
}: ComponentProps<"button"> & {
  icon?: ReactNode;
  trailing?: ReactNode;
  destructive?: boolean;
}) {
  return (
    <button
      type="button"
      className={cn(
        "flex min-h-11 w-full items-center gap-3 rounded-md px-3 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent disabled:pointer-events-none disabled:opacity-50 [&_svg]:size-4 [&_svg]:shrink-0",
        destructive ? "text-destructive [&_svg]:text-destructive" : "[&_svg]:text-muted-foreground",
        className,
      )}
      {...props}
    >
      {icon}
      <span className="min-w-0 flex-1 truncate">{children}</span>
      {trailing && <span className="text-muted-foreground text-xs tabular-nums">{trailing}</span>}
    </button>
  );
}

/** An external link with the look of a PanelAction (opens in a new tab). */
export function PanelLink({
  icon,
  children,
  className,
  ...props
}: ComponentProps<"a"> & { icon?: ReactNode }) {
  return (
    <a
      target="_blank"
      rel="noreferrer noopener"
      className={cn(
        "flex min-h-11 w-full items-center gap-3 rounded-md px-3 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground",
        className,
      )}
      {...props}
    >
      {icon}
      <span className="min-w-0 flex-1 truncate">{children}</span>
    </a>
  );
}

/** Small heading that groups PanelActions (e.g. "Export"). */
export function PanelGroupLabel({ icon, children }: { icon?: ReactNode; children: ReactNode }) {
  return (
    <p className="flex items-center gap-2 px-3 pt-3 pb-1 font-medium text-muted-foreground text-xs [&_svg]:size-3.5">
      {icon}
      {children}
    </p>
  );
}

export function PanelSeparator() {
  return <hr className="mx-1 my-1.5 border-border" />;
}
