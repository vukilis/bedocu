import { FolderIcon, GlobeIcon, ShieldIcon, UsersIcon } from "lucide-react";
import {
  TAB_LABEL,
  TAB_LIST,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@/components/ui/tabs";
import { PageTitle } from "@/features/topnav/slot";
import { CategoriesPanel } from "./CategoriesPanel";
import { RolesPanel } from "./RolesPanel";
import { SharesPanel } from "./SharesPanel";
import { UsersPanel } from "./UsersPanel";

type Tab = "users" | "roles" | "categories" | "shares";

const isTab = (v: string): v is Tab =>
  v === "users" || v === "roles" || v === "categories" || v === "shares";

/** Admin panel: users, roles (with category bindings), all categories and public links. */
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
            <TabsTrigger value="categories" title="Categories">
              <FolderIcon /> <span className={TAB_LABEL}>Categories</span>
            </TabsTrigger>
            <TabsTrigger value="shares" title="Public links">
              <GlobeIcon /> <span className={TAB_LABEL}>Public links</span>
            </TabsTrigger>
          </TabsList>
          <TabsContent value="users" className="pt-2">
            <UsersPanel />
          </TabsContent>
          <TabsContent value="roles" className="pt-2">
            <RolesPanel />
          </TabsContent>
          <TabsContent value="categories" className="pt-2">
            <CategoriesPanel />
          </TabsContent>
          <TabsContent value="shares" className="pt-2">
            <SharesPanel />
          </TabsContent>
        </Tabs>
      </div>
    </>
  );
}
