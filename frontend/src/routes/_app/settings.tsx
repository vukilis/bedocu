import { createFileRoute } from "@tanstack/react-router";
import { SettingsPage } from "@/features/settings/SettingsPage";
import { SETTINGS_SECTIONS, type SettingsTab } from "@/features/sidebar/sections";

// The tab list comes from the sidebar's sections (already in the main
// bundle), not from features/settings, so validateSearch doesn't pull the
// settings chunk in; the component is code-split.
const tabs: readonly string[] = SETTINGS_SECTIONS.map((s) => s.value);

interface SettingsSearch {
  tab?: SettingsTab;
  /** The Collections tab's project; dropped on other tabs. */
  project?: number;
}

export const Route = createFileRoute("/_app/settings")({
  validateSearch: (search: Record<string, unknown>): SettingsSearch => {
    const t = search.tab;
    if (!tabs.includes(t as string) || t === "profile") return {};
    const tab = t as SettingsTab;
    const project = Number(search.project);
    return tab === "collections" && Number.isInteger(project) && project > 0
      ? { tab, project }
      : { tab };
  },
  component: SettingsRoute,
});

function SettingsRoute() {
  const { tab = "profile", project } = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <SettingsPage
      tab={tab}
      project={project}
      onProjectChange={(id) =>
        navigate({ search: { tab: "collections", project: id }, replace: true })
      }
      onProjectReset={() => navigate({ search: { tab: "collections" }, replace: true })}
    />
  );
}
