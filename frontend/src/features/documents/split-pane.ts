import { createContext, useContext } from "react";
import type { Pane } from "./split";

/** The pane a read view is rendered in while split view is open. */
export interface SplitPane {
  side: Pane;
  /** Closes this pane; the other one stays as the normal read view. */
  close: () => void;
}

export const SplitPaneContext = createContext<SplitPane | null>(null);

/** The split pane around the caller, or null outside split view. */
export function useSplitPane(): SplitPane | null {
  return useContext(SplitPaneContext);
}
