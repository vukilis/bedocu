import { createContext, type ReactNode, useContext, useState } from "react";
import { createPortal } from "react-dom";

const SlotContext = createContext<{
  el: HTMLElement | null;
  setEl: (el: HTMLElement | null) => void;
} | null>(null);

/** Holds the top nav's title slot element. Wrap the app layout in it. */
export function TopNavSlotProvider({ children }: { children: ReactNode }) {
  const [el, setEl] = useState<HTMLElement | null>(null);
  return <SlotContext value={{ el, setEl }}>{children}</SlotContext>;
}

/** Ref callback for the element that hosts the slot (used by TopNav). */
export function useTopNavSlotRef() {
  const ctx = useContext(SlotContext);
  if (!ctx) throw new Error("useTopNavSlotRef must be used inside <TopNavSlotProvider>");
  return ctx.setEl;
}

/**
 * Renders its children into the left part of the top nav (page title,
 * breadcrumbs, document title, ...). Pages mount it; it disappears with them.
 */
export function TopNavSlot({ children }: { children: ReactNode }) {
  const ctx = useContext(SlotContext);
  return ctx?.el ? createPortal(children, ctx.el) : null;
}

/** Convenience: a page title in the top nav. */
export function PageTitle({ children }: { children: ReactNode }) {
  return (
    <TopNavSlot>
      <h1 className="truncate font-semibold text-sm">{children}</h1>
    </TopNavSlot>
  );
}
