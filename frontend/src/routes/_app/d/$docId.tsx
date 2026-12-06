import { createFileRoute, Link, notFound } from "@tanstack/react-router";
import { FileQuestionIcon } from "lucide-react";
import { Skeleton } from "@/components/ui/skeleton";
import { DocumentEditor } from "@/features/documents/DocumentEditor";
import { preloadEditor } from "@/features/editor/preload";
import { PageTitle } from "@/features/topnav/slot";
import { isApiError } from "@/lib/api/client";
import { documentQueryOptions, useDocument } from "@/lib/api/documents";

// docId is a plain string param (links pass { docId: String(id) }); parsed here.
function parseId(docId: string): number | null {
  const id = Number(docId);
  return Number.isSafeInteger(id) && id > 0 ? id : null;
}

export const Route = createFileRoute("/_app/d/$docId")({
  // Start loading while the route chunk loads; the component handles pending/errors.
  loader: ({ context, params }) => {
    const id = parseId(params.docId);
    if (id === null) throw notFound();
    void context.queryClient.prefetchQuery(documentQueryOptions(id));
    preloadEditor(); // Monaco chunk in parallel with the document
  },
  component: DocumentPage,
});

function DocumentPage() {
  const { docId } = Route.useParams();
  const doc = useDocument(parseId(docId) ?? 0);

  if (doc.isPending) {
    return (
      <div className="flex flex-col gap-3 p-4">
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-[60svh] w-full" />
      </div>
    );
  }
  if (doc.isError) {
    const missing = isApiError(doc.error) && doc.error.status === 404;
    return (
      <>
        <PageTitle>{missing ? "Not found" : "Error"}</PageTitle>
        <div className="mx-auto flex max-w-md flex-col items-center gap-3 px-6 py-20 text-center">
          <FileQuestionIcon className="size-8 text-muted-foreground" aria-hidden="true" />
          <p className="text-sm">
            {missing
              ? "This note does not exist, was archived, or you don't have access to it."
              : "Could not load the note."}
          </p>
          <Link to="/" className="text-muted-foreground text-sm underline underline-offset-4">
            Go home
          </Link>
        </div>
      </>
    );
  }
  // Keyed by id: switching notes starts from that note's server state.
  return <DocumentEditor key={doc.data.id} doc={doc.data} />;
}
