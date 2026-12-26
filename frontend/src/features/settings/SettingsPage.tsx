import { lazy, Suspense } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import { SETTINGS_SECTIONS, type SettingsTab } from "@/features/sidebar/sections";
import { PageTitle } from "@/features/topnav/slot";
import { AccountPanel } from "./AccountPanel";
import { CollectionsManagerPanel } from "./CollectionsManagerPanel";
import { LogsPanel } from "./LogsPanel";
import { PreferencesPanel } from "./PreferencesPanel";
import { ProfilePanel } from "./ProfilePanel";
import { ProjectsManagerPanel } from "./ProjectsManagerPanel";
import { SecurityPanel } from "./SecurityPanel";
import { SessionsPanel } from "./SessionsPanel";
import { ShortcutsPanel } from "./ShortcutsPanel";
import { TagsManagerPanel } from "./TagsManagerPanel";
import { TemplatesManagerPanel } from "./TemplatesManagerPanel";

// Chunks of their own: rarely opened, and they used to be separate routes.
const ArchivePage = lazy(() =>
  import("@/features/archive/ArchivePage").then((m) => ({ default: m.ArchivePage })),
);
const AttachmentsPage = lazy(() =>
  import("@/features/attachments/AttachmentsPage").then((m) => ({ default: m.AttachmentsPage })),
);
const ApiKeysPanel = lazy(() =>
  import("./ApiKeysPanel").then((m) => ({ default: m.ApiKeysPanel })),
);
const WebhooksPanel = lazy(() =>
  import("./WebhooksPanel").then((m) => ({ default: m.WebhooksPanel })),
);
const AuthorizedAppsPanel = lazy(() =>
  import("./AuthorizedAppsPanel").then((m) => ({ default: m.AuthorizedAppsPanel })),
);
const ApiDocsPanel = lazy(() =>
  import("./ApiDocsPanel").then((m) => ({ default: m.ApiDocsPanel })),
);
const AboutPage = lazy(() =>
  import("@/features/about/AboutPage").then((m) => ({ default: m.AboutPage })),
);

type Tab = SettingsTab;

/** Content width per tab: the tables get more room, About less. */
const WIDTH: Partial<Record<Tab, string>> = {
  archive: "max-w-5xl",
  attachments: "max-w-5xl",
  "api-docs": "max-w-5xl",
  about: "max-w-xl",
};

/**
 * Settings: profile, security (sign-in methods, email, password), preferences, keyboard shortcuts, managers for projects, collections and
 * templates, sessions, activity log, account management, archive,
 * attachments, developer tools and about. `project` is the
 * Collections tab's project (from the URL). The sidebar lists the sections
 * (SectionNav); the page shows only the current one.
 */
export function SettingsPage({
  tab,
  project,
  onProjectChange,
  onProjectReset,
}: {
  tab: Tab;
  project: number | undefined;
  /** Shows the Collections tab with this project. */
  onProjectChange: (projectId: number) => void;
  /** Drops the Collections tab's project from the URL. */
  onProjectReset: () => void;
}) {
  const label = SETTINGS_SECTIONS.find((t) => t.value === tab)?.label;
  return (
    <>
      <PageTitle>{label ? `Settings · ${label}` : "Settings"}</PageTitle>
      <div className={`mx-auto flex w-full ${WIDTH[tab] ?? "max-w-4xl"} flex-col gap-4 p-4 sm:p-6`}>
        <Suspense fallback={<Skeleton className="h-24" />}>
          <SettingsPanel
            tab={tab}
            project={project}
            onProjectChange={onProjectChange}
            onProjectReset={onProjectReset}
          />
        </Suspense>
      </div>
    </>
  );
}

function SettingsPanel({
  tab,
  project,
  onProjectChange,
  onProjectReset,
}: {
  tab: Tab;
  project: number | undefined;
  onProjectChange: (projectId: number) => void;
  onProjectReset: () => void;
}) {
  switch (tab) {
    case "profile":
      return <ProfilePanel />;
    case "security":
      return <SecurityPanel />;
    case "preferences":
      return <PreferencesPanel />;
    case "shortcuts":
      return <ShortcutsPanel />;
    case "projects":
      return <ProjectsManagerPanel onOpenCollections={onProjectChange} />;
    case "collections":
      return (
        <CollectionsManagerPanel
          projectId={project}
          onProjectChange={onProjectChange}
          onProjectReset={onProjectReset}
        />
      );
    case "templates":
      return <TemplatesManagerPanel />;
    case "tags":
      return <TagsManagerPanel />;
    case "sessions":
      return <SessionsPanel />;
    case "logs":
      return <LogsPanel />;
    case "account":
      return <AccountPanel />;
    case "archive":
      return <ArchivePage />;
    case "attachments":
      return <AttachmentsPage />;
    case "api-keys":
      return <ApiKeysPanel />;
    case "webhooks":
      return <WebhooksPanel />;
    case "apps":
      return <AuthorizedAppsPanel />;
    case "api-docs":
      return <ApiDocsPanel />;
    case "about":
      return <AboutPage />;
  }
}
