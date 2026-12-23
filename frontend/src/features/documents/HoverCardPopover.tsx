// The popover of a hover card (see use-hover-card.tsx), next to its anchor.
import { Popover as PopoverPrimitive } from "radix-ui";
import { type ReactNode, useRef } from "react";
import { Popover, PopoverContent } from "@/components/ui/popover";
import { cn } from "@/lib/utils";
import type { HoverCard } from "./use-hover-card";

export function HoverCardPopover({
  card,
  className,
  children,
}: {
  card: HoverCard;
  className?: string;
  children: ReactNode;
}) {
  const anchorRef = useRef<HTMLElement>(card.anchor);
  anchorRef.current = card.anchor;
  return (
    <Popover
      open
      onOpenChange={(open) => {
        if (!open) card.onClose();
      }}
    >
      <PopoverPrimitive.Anchor virtualRef={anchorRef} />
      <PopoverContent
        side="bottom"
        align="start"
        collisionPadding={8}
        className={cn("w-80 p-3 text-sm", className)}
        role="tooltip"
        // A hover card: the focus stays on the page (and on a focused anchor).
        onOpenAutoFocus={(e) => e.preventDefault()}
        onCloseAutoFocus={(e) => e.preventDefault()}
        onPointerEnter={card.onPointerEnter}
        onPointerLeave={card.onPointerLeave}
      >
        {children}
      </PopoverContent>
    </Popover>
  );
}
