import { createFileRoute, useNavigate } from "@tanstack/react-router";
import {
  DocumentNotFound,
  DocumentScreen,
  DocumentSkeleton,
} from "@/features/documents/DocumentScreen";
import { preloadPreview } from "@/features/editor/preload";
import { categoriesQueryOptions, useCategories, useCategoryDocuments } from "@/lib/api/categories";
import { parseDocumentPath } from "@/lib/doc-path";

// /docs/<category>/[<folder>/...]<doc>: the readable link "Copy link" gives.
// Resolved on the client from the categories and documents the user can read,
// so a path into a hidden category is "not found", like /d/<id>.
export const Route = createFileRoute("/_app/docs/$")({
  loader: ({ context }) => {
    void context.queryClient.prefetchQuery(categoriesQueryOptions);
    preloadPreview();
  },
  component: DocumentPathPage,
});

function DocumentPathPage() {
  const { _splat = "" } = Route.useParams();
  const navigate = useNavigate();
  const loc = parseDocumentPath(_splat);
  const categories = useCategories();
  const category = loc ? categories.data?.find((c) => c.slug === loc.category) : undefined;
  const docs = useCategoryDocuments(category?.id ?? 0, { enabled: category !== undefined });

  if (!loc) return <DocumentNotFound />;
  if (categories.isPending) return <DocumentSkeleton />;
  if (categories.isError) return <DocumentNotFound error />;
  if (!category) return <DocumentNotFound />;
  if (docs.isPending) return <DocumentSkeleton />;
  if (docs.isError) return <DocumentNotFound error />;
  const doc = docs.data.find((d) => d.folder === loc.folder && d.slug === loc.slug);
  if (!doc) return <DocumentNotFound />;
  // The editor lives at /d/<id>: renaming or moving the note changes this path.
  return (
    <DocumentScreen
      id={doc.id}
      edit={false}
      onEdit={() =>
        void navigate({
          to: "/d/$docId",
          params: { docId: String(doc.id) },
          search: { edit: true },
          replace: true,
        })
      }
    />
  );
}
