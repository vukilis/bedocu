import { createFileRoute, Link, redirect } from "@tanstack/react-router";
import { FolderPlusIcon, PlusIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { requestOpenSearch } from "@/features/search/open-search";
import { requestExpandProject } from "@/features/sidebar/expanded";
import { RecentChanges } from "@/features/start-view/RecentChanges";
import {
  loadLastNote,
  parseStartView,
  recentProjectId,
  redirectDocId,
  takeFirstLanding,
} from "@/features/start-view/start-view";
import { PageTitle } from "@/features/topnav/slot";
import { documentQueryOptions, viewOnlyDocument } from "@/lib/api/documents";
import { preferencesQueryOptions, usePreferences } from "@/lib/api/preferences";
import { useProjects } from "@/lib/api/projects";

export const Route = createFileRoute("/_app/")({
  // The start view (AGENTS.md v4.0.0). Redirects (`last`, `document:<id>`),
  // opening the search palette and expanding a project happen only when `/`
  // is the first app page of a page load (a fresh visit, or the landing after
  // login; see _app.tsx), so Home stays reachable afterwards. The recent changes list of `recent` /
  // `project:<id>` is part of the home page and shows on every visit.
  loader: async ({ context, preload }) => {
    if (preload || !takeFirstLanding()) return { first: false };
    const qc = context.queryClient;
    const prefs = await qc.ensureQueryData(preferencesQueryOptions).catch(() => null);
    const docId = redirectDocId(parseStartView(prefs?.start_view), loadLastNote());
    if (docId !== undefined) {
      // A note that is gone or hidden falls back to home; a view-only one
      // still opens (its "no access to content" screen).
      const ok = await qc.ensureQueryData(documentQueryOptions(docId)).then(
        () => true,
        (err: unknown) => viewOnlyDocument(err) !== null,
      );
      if (ok) throw redirect({ to: "/d/$docId", params: { docId: String(docId) }, replace: true });
    }
    return { first: true };
  },
  component: HomePage,
});

function HomePage() {
  const { user } = Route.useRouteContext();
  const { first } = Route.useLoaderData();
  const projects = useProjects();
  const prefs = usePreferences().data;
  const target = parseStartView(prefs?.start_view);
  const brandDescription = prefs?.brand_description?.trim();
  const [createOpen, setCreateOpen] = useState(false);
  const empty = projects.data?.length === 0;

  // project:<id> only while the project is visible; else the plain home.
  const startProject =
    target.kind === "project" ? projects.data?.find((p) => p.id === target.id) : undefined;
  const recentId = target.kind === "project" && !startProject ? undefined : recentProjectId(target);

  const searchOpened = useRef(false);
  useEffect(() => {
    if (!first || searchOpened.current || target.kind !== "search") return;
    searchOpened.current = true;
    requestOpenSearch();
  }, [first, target.kind]);

  const expanded = useRef(false);
  const startProjectId = startProject?.id;
  useEffect(() => {
    if (!first || expanded.current || startProjectId === undefined) return;
    expanded.current = true;
    requestExpandProject(startProjectId);
  }, [first, startProjectId]);

  return (
    <>
      <PageTitle>Home</PageTitle>
      <div
        className={
          recentId === undefined
            ? "mx-auto flex max-w-lg flex-col items-center gap-4 px-6 py-20 text-center"
            : "mx-auto flex max-w-lg flex-col items-center gap-4 px-6 pt-12 pb-6 text-center"
        }
      >
        <h2 className="font-semibold text-2xl tracking-tight">
          Welcome, {user.display_name || user.username}
        </h2>
        {brandDescription && (
          <p className="whitespace-pre-line text-balance text-sm">{brandDescription}</p>
        )}
        <p className="text-muted-foreground text-sm">
          {empty
            ? "Start by creating a project to hold your documents, then write your first note."
            : "Pick a document from the sidebar, or start a new note."}
        </p>
        <div className="flex flex-wrap justify-center gap-2">
          {empty && (
            <Button variant="outline" onClick={() => setCreateOpen(true)}>
              <FolderPlusIcon /> Create project
            </Button>
          )}
          <Button asChild>
            <Link to="/new">
              <PlusIcon /> New Note
            </Link>
          </Button>
        </div>
      </div>
      {recentId !== undefined && !empty && (
        <div className="mx-auto w-full max-w-2xl px-6 pb-12">
          <RecentChanges
            projectId={recentId}
            title={startProject ? `Recent changes in ${startProject.name}` : "Recent changes"}
          />
        </div>
      )}
      <CreateProjectDialog open={createOpen} onOpenChange={setCreateOpen} />
    </>
  );
}
