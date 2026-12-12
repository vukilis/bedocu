import { createFileRoute } from "@tanstack/react-router";
import { SettingsPage } from "@/features/settings/SettingsPage";

// Kept here (not imported from features/settings) so validateSearch doesn't
// pull the settings chunk into the main bundle; the component is code-split.
const tabs = [
  "profile",
  "preferences",
  "projects",
  "collections",
  "templates",
  "sessions",
  "logs",
  "account",
] as const;
export type SettingsTab = (typeof tabs)[number];

interface SettingsSearch {
  tab?: SettingsTab;
  /** The Collections tab's project; dropped on other tabs. */
  project?: number;
}

export const Route = createFileRoute("/_app/settings")({
  validateSearch: (search: Record<string, unknown>): SettingsSearch => {
    const t = search.tab;
    if (!tabs.includes(t as SettingsTab) || t === "profile") return {};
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
      onTabChange={(t) => navigate({ search: t === "profile" ? {} : { tab: t }, replace: true })}
      project={project}
      onProjectChange={(id) =>
        navigate({ search: { tab: "collections", project: id }, replace: true })
      }
      onProjectReset={() => navigate({ search: { tab: "collections" }, replace: true })}
    />
  );
}
