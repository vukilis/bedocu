// Settings → Preferences → Tabs: the tab bar above the note.
import { useId } from "react";
import {
  PINNED_TAB_OPTIONS,
  pinnedTabs,
  TABS_MODE_OPTIONS,
  tabsMode,
} from "@/features/tabs/options";
import type { Preferences, PreferencesPatch } from "@/lib/api/types";
import { CheckRow, Section, SelectRow } from "./pref-ui";

export function TabsSection({
  prefs,
  save,
}: {
  prefs: Preferences;
  save: (patch: PreferencesPatch) => void;
}) {
  const id = useId();
  return (
    <Section title="Tabs" description="Open notes as tabs above the note. Phones never show tabs.">
      <CheckRow
        id={id}
        label="Tabs"
        hint="Turn it off to see one note at a time; your tabs are back when you turn it on again."
        checked={prefs.show_tabs}
        onChange={(c) => save({ show_tabs: c })}
      />
      <SelectRow
        label="Tab size"
        hint="Compact makes the tab bar lower and the tabs narrower, so more of them fit."
        value={tabsMode(prefs.tabs_mode)}
        options={TABS_MODE_OPTIONS}
        disabled={!prefs.show_tabs}
        onChange={(v) => save({ tabs_mode: v })}
      />
      <SelectRow
        label="Pinned tabs"
        hint="What a pinned tab above the note shows. Its full title is always in the tooltip."
        value={pinnedTabs(prefs.pinned_tabs)}
        options={PINNED_TAB_OPTIONS}
        disabled={!prefs.show_tabs}
        onChange={(v) => save({ pinned_tabs: v })}
      />
    </Section>
  );
}
