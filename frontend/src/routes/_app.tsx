import { createFileRoute, Outlet, redirect } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { AppSidebar } from "@/features/sidebar/AppSidebar";
import { SidebarProvider } from "@/features/sidebar/sidebar-context";
import { takeFirstLanding } from "@/features/start-view/start-view";
import { TabsProvider, useTabLinkClicks } from "@/features/tabs/store";
import { TabBar } from "@/features/tabs/TabBar";
import { ThemeSync } from "@/features/theme/theme-provider";
import { TopNavSlotProvider } from "@/features/topnav/slot";
import { TopNav } from "@/features/topnav/TopNav";
import { meQueryOptions, useMe } from "@/lib/api/auth";
import { preferencesQueryOptions } from "@/lib/api/preferences";
import { projectsQueryOptions } from "@/lib/api/projects";
import { useLiveEvents } from "@/lib/live";

/**
 * Pathless layout for every page that needs a login: sidebar on the left,
 * top nav + page on the right. Child routes get the user from the route
 * context (`Route.useRouteContext().user`) or `useMe()`.
 */
export const Route = createFileRoute("/_app")({
  beforeLoad: async ({ context, location, preload }) => {
    const user = await context.queryClient.ensureQueryData(meQueryOptions);
    if (!user) {
      throw redirect({ to: "/login", search: { redirect: location.href } });
    }
    // An admin asked for a new password: nothing else works until it is set.
    if (user.must_change_password) {
      throw redirect({ to: "/change-password", search: { redirect: location.href } });
    }
    // The start view applies only when `/` is the first app page of a page
    // load; landing anywhere else uses it up (see routes/_app/index.tsx).
    if (!preload && location.pathname !== "/") takeFirstLanding();
    return { user };
  },
  // Start the shell's requests while the route chunks load; don't block on them.
  loader: ({ context }) => {
    void context.queryClient.prefetchQuery(preferencesQueryOptions);
    void context.queryClient.prefetchQuery(projectsQueryOptions);
  },
  component: AppLayout,
});

function AppLayout() {
  const { user: initialUser } = Route.useRouteContext();
  // Live value (e.g. after a profile edit); the guard's snapshot until then.
  const user = useMe().data ?? initialUser;
  // One event stream per tab while signed in (closed on logout: the layout unmounts).
  useLiveEvents(true);
  return (
    <SidebarProvider>
      <TabsProvider userId={user.id}>
        <TopNavSlotProvider>
          <ThemeSync />
          <Shell>
            <AppSidebar />
            <div className="flex min-w-0 flex-1 flex-col">
              <TopNav user={user} />
              <TabBar />
              {/* relative: absolutely positioned content (e.g. sr-only tables)
                  stays inside this scroller instead of growing the page. */}
              <main className="relative min-h-0 flex-1 overflow-y-auto">
                <Outlet />
              </main>
            </div>
          </Shell>
        </TopNavSlotProvider>
      </TabsProvider>
    </SidebarProvider>
  );
}

/** The app's frame; note links in it (menus and popovers too) open in tabs on a middle or Ctrl/Cmd click. */
function Shell({ children }: { children: ReactNode }) {
  return (
    <div className="flex h-svh overflow-hidden" {...useTabLinkClicks()}>
      {children}
    </div>
  );
}
