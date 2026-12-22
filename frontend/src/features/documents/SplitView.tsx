import { useRouter } from "@tanstack/react-router";
import type { MouseEvent, ReactNode } from "react";
import { toast } from "sonner";
import { useDocument, viewOnlyDocument } from "@/lib/api/documents";
import { cn } from "@/lib/utils";
import { DocumentScreen } from "./DocumentScreen";
import { hrefWithSearch, type Pane, parseNoteHref } from "./split";
import { useResolveNotePath, useSplitNavigate } from "./split-nav";
import { SplitPaneContext } from "./split-pane";

/** A note's title for the pane tabs (from the shared document query). */
function useTitle(id: number): string {
  const doc = useDocument(id);
  const summary = doc.data ?? viewOnlyDocument(doc.error);
  if (summary) return summary.title || "Untitled";
  return doc.isPending ? "…" : "Not found";
}

function PaneBox({
  side,
  active,
  rightId,
  children,
}: {
  side: Pane;
  active: boolean;
  /** The right note: links in the left pane keep it. */
  rightId: number;
  children: ReactNode;
}) {
  const router = useRouter();
  const nav = useSplitNavigate();
  const resolve = useResolveNotePath();
  const select = () => {
    if (!active) nav.select(side);
  };

  // In-app note links (rendered note, breadcrumb, backlinks) open in this
  // pane; the other pane stays. Runs before the preview's and the router
  // Link's own handlers, which skip a prevented click.
  const onClickCapture = (e: MouseEvent) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
      return;
    }
    const a = e.target instanceof Element ? e.target.closest("a") : null;
    const href = a?.getAttribute("href");
    if (!a || !href || a.target || a.hasAttribute("download")) return;
    const link = parseNoteHref(href);
    if (!link) return;
    e.preventDefault();
    if (side === "left") {
      router.history.push(hrefWithSearch(href, { split: rightId }));
    } else if (link.kind === "id") {
      nav.openRight(link.id);
    } else {
      resolve(link.splat).then(nav.openRight, () => toast.error("Could not open the note."));
    }
  };

  const close = side === "left" ? () => nav.closeLeft(rightId) : nav.closeRight;
  return (
    <SplitPaneContext value={{ side, close }}>
      <section
        aria-label={side === "left" ? "Left note" : "Right note"}
        data-active={active}
        onPointerDownCapture={select}
        onFocusCapture={select}
        onClickCapture={onClickCapture}
        className={cn(
          "flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden lg:rounded-md lg:border lg:transition-colors",
          active ? "lg:border-primary lg:ring-1 lg:ring-primary/40" : "max-lg:hidden",
        )}
      >
        {children}
      </section>
    </SplitPaneContext>
  );
}

/**
 * Split view: the route's note (left) and the `?split=` note (right), both
 * as read views. lg+ side by side, the selected pane outlined; below lg only
 * the selected pane, with tabs to switch.
 */
export function SplitView({
  leftId,
  rightId,
  pane,
  left,
}: {
  leftId: number;
  rightId: number;
  pane: Pane;
  /** The left pane's screen (the route renders it, with its edit handler). */
  left: ReactNode;
}) {
  const nav = useSplitNavigate();
  const titles = { left: useTitle(leftId), right: useTitle(rightId) };
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div role="tablist" aria-label="Split view" className="flex border-b lg:hidden">
        {(["left", "right"] as const).map((side) => (
          <button
            key={side}
            type="button"
            role="tab"
            aria-selected={pane === side}
            onClick={() => nav.select(side)}
            className={cn(
              "min-w-0 flex-1 truncate border-b-2 px-3 py-2 text-sm outline-none focus-visible:bg-accent",
              pane === side
                ? "border-primary font-medium"
                : "border-transparent text-muted-foreground",
            )}
          >
            {titles[side]}
          </button>
        ))}
      </div>
      <div className="flex min-h-0 flex-1 gap-2 lg:p-2">
        <PaneBox side="left" active={pane === "left"} rightId={rightId}>
          {left}
        </PaneBox>
        <PaneBox side="right" active={pane === "right"} rightId={rightId}>
          {/* Keyed: another note starts from its own state (TOC, history dialog). */}
          <DocumentScreen key={rightId} id={rightId} edit={false} onEdit={() => {}} />
        </PaneBox>
      </div>
    </div>
  );
}
