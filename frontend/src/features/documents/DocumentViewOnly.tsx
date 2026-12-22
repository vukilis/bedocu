import { LockIcon } from "lucide-react";
import { PageTitle } from "@/features/topnav/slot";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects } from "@/lib/api/projects";
import type { DocumentSummary } from "@/lib/api/types";
import { DocumentBreadcrumb } from "./DocumentBreadcrumb";
import { LastModified } from "./LastModified";
import { useSplitPane } from "./split-pane";

/**
 * A note in a view-only project: the user's role shows the project and its
 * titles, but the server never sends the content (403 view_only), so only the
 * summary is shown.
 */
export function DocumentViewOnly({ doc }: { doc: DocumentSummary }) {
  const project = useProjects().data?.find((c) => c.id === doc.project_id);
  const prefs = usePreferences().data;
  const title = doc.title || "Untitled";
  // The right pane of split view leaves the page title to the left one.
  const rightPane = useSplitPane()?.side === "right";

  return (
    <>
      {!rightPane && <PageTitle>{title}</PageTitle>}
      <div className="flex h-full min-h-0 flex-col bg-background">
        <div className="flex flex-col border-b px-3 py-2 md:px-4">
          <DocumentBreadcrumb doc={doc} />
          <h1 className="truncate font-semibold text-lg leading-7">{title}</h1>
        </div>
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
          <LockIcon className="size-8 text-muted-foreground" aria-hidden="true" />
          <p className="max-w-sm text-sm">
            You can see this note in the list, but not its content.
          </p>
          <p className="max-w-sm text-muted-foreground text-xs">
            Ask an admin for read access to {project ? `“${project.name}”` : "this project"}.
          </p>
        </div>
        <div className="flex min-h-8 items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
          <LastModified at={doc.updated_at} by={doc.updated_by?.username} prefs={prefs} />
        </div>
      </div>
    </>
  );
}
