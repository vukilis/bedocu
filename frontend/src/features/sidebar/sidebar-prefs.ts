import { usePreferences } from "@/lib/api/preferences";

/**
 * The sidebar's preferences. Optional sections wait for the preferences, so
 * a hidden one doesn't flash on load; if they can't be loaded, all show.
 */
export function useSidebarPrefs() {
  const { data, isPending } = usePreferences();
  return {
    calendar: !isPending && data?.sidebar_calendar !== false,
    templates: !isPending && data?.sidebar_templates !== false,
    /** For data-density on the sidebar's list area (row sizes in index.css). */
    density: data?.sidebar_density === "compact" ? ("compact" as const) : ("normal" as const),
  };
}
