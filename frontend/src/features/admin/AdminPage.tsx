import { lazy, Suspense } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import { ADMIN_SECTIONS, type AdminTab } from "@/features/sidebar/sections";
import { PageTitle } from "@/features/topnav/slot";
import { DashboardPanel } from "./DashboardPanel";
import { ProjectsPanel } from "./ProjectsPanel";
import { RolesPanel } from "./RolesPanel";
import { SharesPanel } from "./SharesPanel";
import { UsersPanel } from "./UsersPanel";

const AuthenticationPanel = lazy(() =>
  import("./AuthenticationPanel").then((m) => ({ default: m.AuthenticationPanel })),
);
const BlacklistPanel = lazy(() =>
  import("./BlacklistPanel").then((m) => ({ default: m.BlacklistPanel })),
);
const GroupsPanel = lazy(() => import("./GroupsPanel").then((m) => ({ default: m.GroupsPanel })));
const ApplicationsPanel = lazy(() =>
  import("./ApplicationsPanel").then((m) => ({ default: m.ApplicationsPanel })),
);
const IntegrationsPanel = lazy(() =>
  import("./IntegrationsPanel").then((m) => ({ default: m.IntegrationsPanel })),
);
const LogsPanel = lazy(() => import("./LogsPanel").then((m) => ({ default: m.LogsPanel })));
const EmojisPanel = lazy(() => import("./EmojisPanel").then((m) => ({ default: m.EmojisPanel })));

/**
 * Admin panel: dashboard (counts), users, roles (with project bindings), all projects, public
 * links, custom emojis, the sign-in methods (read-only), the blacklist and everyone's
 * activity log. The sidebar lists the sections (SectionNav); the
 * page shows only the current one.
 */
export function AdminPage({ tab }: { tab: AdminTab }) {
  const label = ADMIN_SECTIONS.find((t) => t.value === tab)?.label;
  return (
    <>
      <PageTitle>{label ? `Admin · ${label}` : "Admin"}</PageTitle>
      <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 p-4 sm:p-6">
        <AdminPanel tab={tab} />
      </div>
    </>
  );
}

function AdminPanel({ tab }: { tab: AdminTab }) {
  switch (tab) {
    case "dashboard":
      return <DashboardPanel />;
    case "users":
      return <UsersPanel />;
    case "roles":
      return <RolesPanel />;
    case "groups":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <GroupsPanel />
        </Suspense>
      );
    case "projects":
      return <ProjectsPanel />;
    case "shares":
      return <SharesPanel />;
    case "emojis":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <EmojisPanel />
        </Suspense>
      );
    case "authentication":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <AuthenticationPanel />
        </Suspense>
      );
    case "applications":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <ApplicationsPanel />
        </Suspense>
      );
    case "integrations":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <IntegrationsPanel />
        </Suspense>
      );
    case "blacklist":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <BlacklistPanel />
        </Suspense>
      );
    case "logs":
      return (
        <Suspense fallback={<Skeleton className="h-24" />}>
          <LogsPanel />
        </Suspense>
      );
  }
}
