import {
  BriefcaseIcon,
  LayersIcon,
  LayoutTemplateIcon,
  ListIcon,
  MonitorSmartphoneIcon,
  SlidersHorizontalIcon,
  UserCogIcon,
  UserIcon,
} from "lucide-react";
import {
  TAB_LABEL,
  TAB_LIST,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@/components/ui/tabs";
import { PageTitle } from "@/features/topnav/slot";
import { AccountPanel } from "./AccountPanel";
import { CollectionsManagerPanel } from "./CollectionsManagerPanel";
import { LogsPanel } from "./LogsPanel";
import { PreferencesPanel } from "./PreferencesPanel";
import { ProfilePanel } from "./ProfilePanel";
import { ProjectsManagerPanel } from "./ProjectsManagerPanel";
import { SessionsPanel } from "./SessionsPanel";
import { TemplatesManagerPanel } from "./TemplatesManagerPanel";

const TABS = [
  { value: "profile", label: "Profile", icon: UserIcon },
  { value: "preferences", label: "Preferences", icon: SlidersHorizontalIcon },
  { value: "projects", label: "Projects", icon: BriefcaseIcon },
  { value: "collections", label: "Collections", icon: LayersIcon },
  { value: "templates", label: "Templates", icon: LayoutTemplateIcon },
  { value: "sessions", label: "Sessions", icon: MonitorSmartphoneIcon },
  { value: "logs", label: "Logs", icon: ListIcon },
  { value: "account", label: "Account", icon: UserCogIcon },
] as const;

type Tab = (typeof TABS)[number]["value"];

const isTab = (v: string): v is Tab => TABS.some((t) => t.value === v);

/**
 * Settings: profile, preferences, managers for projects, collections and
 * templates, sessions, activity log and account management. `project` is the
 * Collections tab's project (from the URL).
 */
export function SettingsPage({
  tab,
  onTabChange,
  project,
  onProjectChange,
  onProjectReset,
}: {
  tab: Tab;
  onTabChange: (t: Tab) => void;
  project: number | undefined;
  /** Shows the Collections tab with this project. */
  onProjectChange: (projectId: number) => void;
  /** Drops the Collections tab's project from the URL. */
  onProjectReset: () => void;
}) {
  return (
    <>
      <PageTitle>Settings</PageTitle>
      <div className="mx-auto flex w-full max-w-4xl flex-col gap-4 p-4 sm:p-6">
        <Tabs
          value={tab}
          onValueChange={(v) => {
            if (isTab(v)) onTabChange(v);
          }}
        >
          <TabsList className={TAB_LIST}>
            {TABS.map(({ value, label, icon: Icon }) => (
              <TabsTrigger key={value} value={value} title={label}>
                <Icon /> <span className={TAB_LABEL}>{label}</span>
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value="profile" className="pt-2">
            <ProfilePanel />
          </TabsContent>
          <TabsContent value="preferences" className="pt-2">
            <PreferencesPanel />
          </TabsContent>
          <TabsContent value="projects" className="pt-2">
            <ProjectsManagerPanel onOpenCollections={onProjectChange} />
          </TabsContent>
          <TabsContent value="collections" className="pt-2">
            <CollectionsManagerPanel
              projectId={project}
              onProjectChange={onProjectChange}
              onProjectReset={onProjectReset}
            />
          </TabsContent>
          <TabsContent value="templates" className="pt-2">
            <TemplatesManagerPanel />
          </TabsContent>
          <TabsContent value="sessions" className="pt-2">
            <SessionsPanel />
          </TabsContent>
          <TabsContent value="logs" className="pt-2">
            <LogsPanel />
          </TabsContent>
          <TabsContent value="account" className="pt-2">
            <AccountPanel />
          </TabsContent>
        </Tabs>
      </div>
    </>
  );
}
