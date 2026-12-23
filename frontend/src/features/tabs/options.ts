import type { PinnedTabs, TabsMode } from "@/lib/api/types";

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

/** Choices of the tabs_mode preference (Go: config.TabsModes). */
export const TABS_MODE_OPTIONS: readonly { value: TabsMode; label: string }[] = [
  { value: "normal", label: "Normal" },
  { value: "compact", label: "Compact" },
];

/** The tabs_mode preference, "normal" when unset or unknown. */
export function tabsMode(v: unknown): TabsMode {
  return TABS_MODE_OPTIONS.find((o) => o.value === v)?.value ?? "normal";
}
