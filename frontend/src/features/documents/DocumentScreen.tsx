import { Link } from "@tanstack/react-router";
import { FileQuestionIcon } from "lucide-react";
import { Skeleton } from "@/components/ui/skeleton";
import { PageTitle } from "@/features/topnav/slot";
import { isApiError } from "@/lib/api/client";
import { useDocument, viewOnlyDocument } from "@/lib/api/documents";
import { DocumentEditor } from "./DocumentEditor";
import { DocumentView } from "./DocumentView";
import { DocumentViewOnly } from "./DocumentViewOnly";
import { useSplitPane } from "./split-pane";

export function DocumentSkeleton() {
  return (
    <div className="flex flex-col gap-3 p-4">
      <Skeleton className="h-9 w-full" />
      <Skeleton className="h-[60svh] w-full" />
    </div>
  );
}

/** "Not found" (also for notes the user can't read, so they don't leak) or a load error. */
export function DocumentNotFound({ error = false }: { error?: boolean }) {
  // The right pane of split view leaves the page title to the left one.
  const rightPane = useSplitPane()?.side === "right";
  return (
    <>
      {!rightPane && <PageTitle>{error ? "Error" : "Not found"}</PageTitle>}
      <div className="mx-auto flex max-w-md flex-col items-center gap-3 px-6 py-20 text-center">
        <FileQuestionIcon className="size-8 text-muted-foreground" aria-hidden="true" />
        <p className="text-sm">
          {error
            ? "Could not load the note."
            : "This note does not exist, was archived, or you don't have access to it."}
        </p>
        <Link to="/" className="text-muted-foreground text-sm underline underline-offset-4">
          Go home
        </Link>
      </div>
    </>
  );
}

/**
 * A note by id: the read view, or the editor when `edit` is set and the user
 * can write the project (read-only users always get the read view). In a
 * view-only project only the title and last change are shown.
 */
export function DocumentScreen({
  id,
  edit,
  onEdit,
}: {
  id: number;
  edit: boolean;
  onEdit: () => void;
}) {
  const doc = useDocument(id);

  if (doc.isPending) return <DocumentSkeleton />;
  if (doc.isError) {
    const viewOnly = viewOnlyDocument(doc.error);
    if (viewOnly) return <DocumentViewOnly doc={viewOnly} />;
    return <DocumentNotFound error={!(isApiError(doc.error) && doc.error.status === 404)} />;
  }
  // Effective access at the note's location (a collection override may differ from the project).
  const readOnly = !doc.data.can_write;
  if (!edit || readOnly) return <DocumentView doc={doc.data} onEdit={onEdit} />;
  // Keyed by id: switching notes starts from that note's server state.
  return <DocumentEditor key={doc.data.id} doc={doc.data} />;
}
