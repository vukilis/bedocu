import type { PinnedTabs } from "@/lib/api/types";

/** Choices of the pinned_tabs preference (Go: config.PinnedTabModes). */
export const PINNED_TAB_OPTIONS: readonly { value: PinnedTabs; label: string }[] = [
  { value: "icon", label: "Icon only" },
  { value: "short", label: "Short title" },
  { value: "full", label: "Full title" },
];

/** The pinned_tabs preference, "short" when unset or unknown. */
export function pinnedTabs(v: unknown): PinnedTabs {
  return PINNED_TAB_OPTIONS.find((o) => o.value === v)?.value ?? "short";
}
