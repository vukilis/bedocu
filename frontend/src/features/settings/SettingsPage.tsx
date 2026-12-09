import {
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
import { LogsPanel } from "./LogsPanel";
import { PreferencesPanel } from "./PreferencesPanel";
import { ProfilePanel } from "./ProfilePanel";
import { SessionsPanel } from "./SessionsPanel";

const TABS = [
  { value: "profile", label: "Profile", icon: UserIcon },
  { value: "preferences", label: "Preferences", icon: SlidersHorizontalIcon },
  { value: "sessions", label: "Sessions", icon: MonitorSmartphoneIcon },
  { value: "logs", label: "Logs", icon: ListIcon },
  { value: "account", label: "Account", icon: UserCogIcon },
] as const;

type Tab = (typeof TABS)[number]["value"];

const isTab = (v: string): v is Tab => TABS.some((t) => t.value === v);

/** Settings: profile, preferences, sessions, activity log and account management. */
export function SettingsPage({ tab, onTabChange }: { tab: Tab; onTabChange: (t: Tab) => void }) {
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
