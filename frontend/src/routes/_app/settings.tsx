import { createFileRoute } from "@tanstack/react-router";
import { SettingsPage } from "@/features/settings/SettingsPage";

// Kept here (not imported from features/settings) so validateSearch doesn't
// pull the settings chunk into the main bundle; the component is code-split.
const tabs = ["profile", "preferences", "sessions", "logs", "account"] as const;
export type SettingsTab = (typeof tabs)[number];

interface SettingsSearch {
  tab?: SettingsTab;
}

export const Route = createFileRoute("/_app/settings")({
  validateSearch: (search: Record<string, unknown>): SettingsSearch => {
    const t = search.tab;
    return tabs.includes(t as SettingsTab) && t !== "profile" ? { tab: t as SettingsTab } : {};
  },
  component: SettingsRoute,
});

function SettingsRoute() {
  const { tab = "profile" } = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <SettingsPage
      tab={tab}
      onTabChange={(t) => navigate({ search: t === "profile" ? {} : { tab: t }, replace: true })}
    />
  );
}
