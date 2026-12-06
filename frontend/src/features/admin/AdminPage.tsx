import { FolderIcon, ShieldIcon, UsersIcon } from "lucide-react";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { PageTitle } from "@/features/topnav/slot";
import { CategoriesPanel } from "./CategoriesPanel";
import { RolesPanel } from "./RolesPanel";
import { UsersPanel } from "./UsersPanel";

type Tab = "users" | "roles" | "categories";

const isTab = (v: string): v is Tab => v === "users" || v === "roles" || v === "categories";

/** Admin panel: users, roles (with category bindings) and all categories. */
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
          <TabsList>
            <TabsTrigger value="users">
              <UsersIcon /> Users
            </TabsTrigger>
            <TabsTrigger value="roles">
              <ShieldIcon /> Roles
            </TabsTrigger>
            <TabsTrigger value="categories">
              <FolderIcon /> Categories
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
        </Tabs>
      </div>
    </>
  );
}
