import { createFileRoute, Link } from "@tanstack/react-router";
import { FolderPlusIcon, PlusIcon } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { CreateProjectDialog } from "@/features/projects/CreateProjectDialog";
import { PageTitle } from "@/features/topnav/slot";
import { useProjects } from "@/lib/api/projects";

export const Route = createFileRoute("/_app/")({
  component: HomePage,
});

function HomePage() {
  const { user } = Route.useRouteContext();
  const projects = useProjects();
  const [createOpen, setCreateOpen] = useState(false);
  const empty = projects.data?.length === 0;

  return (
    <>
      <PageTitle>Home</PageTitle>
      <div className="mx-auto flex max-w-lg flex-col items-center gap-4 px-6 py-20 text-center">
        <h2 className="font-semibold text-2xl tracking-tight">
          Welcome, {user.display_name || user.username}
        </h2>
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
      <CreateProjectDialog open={createOpen} onOpenChange={setCreateOpen} />
    </>
  );
}
