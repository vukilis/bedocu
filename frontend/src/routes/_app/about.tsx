import { createFileRoute, redirect } from "@tanstack/react-router";

// Moved into Settings (v2.6.0); the old path keeps working for bookmarks.
export const Route = createFileRoute("/_app/about")({
  beforeLoad: () => {
    throw redirect({ to: "/settings", search: { tab: "about" }, replace: true });
  },
});
