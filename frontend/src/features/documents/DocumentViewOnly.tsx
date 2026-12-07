import { LockIcon } from "lucide-react";
import { PageTitle } from "@/features/topnav/slot";
import { useCategories } from "@/lib/api/categories";
import { usePreferences } from "@/lib/api/preferences";
import type { DocumentSummary } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { DocumentBreadcrumb } from "./DocumentBreadcrumb";

/**
 * A note in a view-only category: the user's role shows the category and its
 * titles, but the server never sends the content (403 view_only), so only the
 * summary is shown.
 */
export function DocumentViewOnly({ doc }: { doc: DocumentSummary }) {
  const category = useCategories().data?.find((c) => c.id === doc.category_id);
  const prefs = usePreferences().data;
  const title = doc.title || "Untitled";

  return (
    <>
      <PageTitle>{title}</PageTitle>
      <div className="flex h-full min-h-0 flex-col bg-background">
        <div className="flex flex-col border-b px-3 py-2 md:px-4">
          <DocumentBreadcrumb categoryId={doc.category_id} folder={doc.folder} />
          <h1 className="truncate font-semibold text-lg leading-7">{title}</h1>
        </div>
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
          <LockIcon className="size-8 text-muted-foreground" aria-hidden="true" />
          <p className="max-w-sm text-sm">
            You can see this note in the list, but not its content.
          </p>
          <p className="max-w-sm text-muted-foreground text-xs">
            Ask an admin for read access to {category ? `“${category.name}”` : "this category"}.
          </p>
        </div>
        <div className="flex min-h-8 flex-wrap items-center gap-x-3 border-t px-3 py-1 text-muted-foreground text-xs md:px-4">
          <span>
            Last modified — {formatDateTime(doc.updated_at, prefs)} — by{" "}
            {doc.updated_by?.username ?? "deleted user"}
          </span>
        </div>
      </div>
    </>
  );
}
