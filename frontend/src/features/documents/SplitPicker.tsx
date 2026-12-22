import { useSplitNavigate, useSplitState } from "./split-nav";

/** What the note menu's "Split view" item does. */
export interface SplitViewMenu {
  /** Split view is open: the item closes it. */
  open: boolean;
  onToggle: () => void;
}

/**
 * The read view's "Split view" menu item: opens the same note in a right
 * pane (selected), so the next note picked in the sidebar or the search
 * replaces it there; while split view is open it closes the right pane.
 */
export function useSplitMenu(docId: number): SplitViewMenu {
  const split = useSplitState();
  const nav = useSplitNavigate();
  return {
    open: split !== null,
    onToggle: split ? nav.closeRight : () => nav.openRight(docId),
  };
}
