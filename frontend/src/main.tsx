import { QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { queryKeys } from "./lib/api/keys";
import { createQueryClient } from "./lib/query";
import { routeTree } from "./routeTree.gen";
import "./index.css";

const queryClient = createQueryClient({
  // Session expired or revoked: forget the user and re-run route guards,
  // which redirect protected pages to /login?redirect=<current page>.
  onUnauthorized: () => {
    queryClient.setQueryData(queryKeys.me, null);
    void router.invalidate();
  },
  // An admin asked for a new password while this tab was open: refresh /me
  // and let the route guard send the user to /change-password.
  onPasswordChangeRequired: () => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.me }).then(() => router.invalidate());
  },
});

const router = createRouter({
  routeTree,
  context: { queryClient },
  defaultPreload: "intent",
  // Let TanStack Query own caching; the router always asks loaders.
  defaultPreloadStaleTime: 0,
  scrollRestoration: true,
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
  interface HistoryState {
    /** The note a /docs/... entry shows; survives renames and moves (see features/documents/links.ts). */
    docId?: number;
    /** Closes tabs once this navigation went through (see features/tabs/store.tsx). */
    closeTabs?: string;
  }
}

const root = document.getElementById("root");
if (!root) throw new Error("#root not found");

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
