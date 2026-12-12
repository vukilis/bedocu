import { FolderIcon, GlobeIcon, ShieldIcon, SmileIcon, UsersIcon } from "lucide-react";
import { lazy, Suspense } from "react";
import { Skeleton } from "@/components/ui/skeleton";
import {
  TAB_LABEL,
  TAB_LIST,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@/components/ui/tabs";
import { PageTitle } from "@/features/topnav/slot";
import { ProjectsPanel } from "./ProjectsPanel";
import { RolesPanel } from "./RolesPanel";
import { SharesPanel } from "./SharesPanel";
import { UsersPanel } from "./UsersPanel";

const EmojisPanel = lazy(() => import("./EmojisPanel").then((m) => ({ default: m.EmojisPanel })));

type Tab = "users" | "roles" | "projects" | "shares" | "emojis";

const isTab = (v: string): v is Tab =>
  v === "users" || v === "roles" || v === "projects" || v === "shares" || v === "emojis";

/** Admin panel: users, roles (with project bindings), all projects, public links and custom emojis. */
export function AdminPage({ tab, onTabChange }: { tab: Tab; onTabChange: (t: Tab) => void }) {
  return (
    <>
      <PageTitle>Admin</PageTitle>
      <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 p-4 sm:p-6">
        <Tabs
          value={tab}
          onValueChange={(v) => {
            if (isTab(v)) onTabChange(v);
          }}
        >
          <TabsList className={TAB_LIST}>
            <TabsTrigger value="users" title="Users">
              <UsersIcon /> <span className={TAB_LABEL}>Users</span>
            </TabsTrigger>
            <TabsTrigger value="roles" title="Roles">
              <ShieldIcon /> <span className={TAB_LABEL}>Roles</span>
            </TabsTrigger>
            <TabsTrigger value="projects" title="Projects">
              <FolderIcon /> <span className={TAB_LABEL}>Projects</span>
            </TabsTrigger>
            <TabsTrigger value="shares" title="Public links">
              <GlobeIcon /> <span className={TAB_LABEL}>Public links</span>
            </TabsTrigger>
            <TabsTrigger value="emojis" title="Emojis">
              <SmileIcon /> <span className={TAB_LABEL}>Emojis</span>
            </TabsTrigger>
          </TabsList>
          <TabsContent value="users" className="pt-2">
            <UsersPanel />
          </TabsContent>
          <TabsContent value="roles" className="pt-2">
            <RolesPanel />
          </TabsContent>
          <TabsContent value="projects" className="pt-2">
            <ProjectsPanel />
          </TabsContent>
          <TabsContent value="shares" className="pt-2">
            <SharesPanel />
          </TabsContent>
          <TabsContent value="emojis" className="pt-2">
            <Suspense fallback={<Skeleton className="h-24" />}>
              <EmojisPanel />
            </Suspense>
          </TabsContent>
        </Tabs>
      </div>
    </>
  );
}
