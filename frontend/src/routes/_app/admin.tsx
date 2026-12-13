import { createFileRoute, redirect } from "@tanstack/react-router";
import { AdminPage } from "@/features/admin/AdminPage";
import { ADMIN_SECTIONS, type AdminTab } from "@/features/sidebar/sections";

// The tab list comes from the sidebar's sections (already in the main
// bundle), not from features/admin, so validateSearch doesn't pull the admin
// chunk in; the component is code-split.
const tabs: readonly string[] = ADMIN_SECTIONS.map((s) => s.value);

interface AdminSearch {
  tab?: AdminTab;
}

export const Route = createFileRoute("/_app/admin")({
  validateSearch: (search: Record<string, unknown>): AdminSearch => {
    const t = search.tab;
    return tabs.includes(t as string) && t !== ADMIN_SECTIONS[0].value
      ? { tab: t as AdminTab }
      : {};
  },
  // UX only: the API enforces admin access itself (403 for everyone else).
  beforeLoad: ({ context }) => {
    if (!context.user.is_admin) throw redirect({ to: "/" });
  },
  component: AdminRoute,
});

function AdminRoute() {
  const { tab = ADMIN_SECTIONS[0].value } = Route.useSearch();
  return <AdminPage tab={tab} />;
}
