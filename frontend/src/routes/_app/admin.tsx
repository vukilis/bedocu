import { createFileRoute, redirect } from "@tanstack/react-router";
import { AdminPage } from "@/features/admin/AdminPage";

// Kept here (not imported from features/admin) so validateSearch doesn't pull
// the admin chunk into the main bundle; the component is code-split.
const tabs = ["users", "roles", "projects", "shares", "emojis"] as const;
export type AdminTab = (typeof tabs)[number];

interface AdminSearch {
  tab?: AdminTab;
}

export const Route = createFileRoute("/_app/admin")({
  validateSearch: (search: Record<string, unknown>): AdminSearch => {
    const t = search.tab;
    return tabs.includes(t as AdminTab) && t !== "users" ? { tab: t as AdminTab } : {};
  },
  // UX only: the API enforces admin access itself (403 for everyone else).
  beforeLoad: ({ context }) => {
    if (!context.user.is_admin) throw redirect({ to: "/" });
  },
  component: AdminRoute,
});

function AdminRoute() {
  const { tab = "users" } = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <AdminPage
      tab={tab}
      onTabChange={(t) => navigate({ search: t === "users" ? {} : { tab: t }, replace: true })}
    />
  );
}
