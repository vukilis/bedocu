import { Link } from "@tanstack/react-router";
import { Skeleton } from "@/components/ui/skeleton";
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useRecentDocuments } from "@/lib/api/workspace";
import { formatDateTime, formatRelative } from "@/lib/datetime";
import { locationLabel } from "@/lib/location-label";

/** Recently changed notes (the `recent` and `project:<id>` start views). */
export function RecentChanges({ projectId, title }: { projectId: number; title: string }) {
  const recent = useRecentDocuments(projectId);
  const prefs = usePreferences().data;
  const now = Date.now();

  return (
    <section aria-labelledby="recent-changes" className="flex flex-col gap-2">
      <h3 id="recent-changes" className="font-semibold text-sm">
        {title}
      </h3>
      {recent.isPending ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-12" />
          <Skeleton className="h-12" />
          <Skeleton className="h-12" />
        </div>
      ) : recent.isError ? (
        <p className="text-destructive text-sm" role="alert">
          {apiErrorMessage(recent.error, "Could not load recent changes.")}
        </p>
      ) : recent.data.length === 0 ? (
        <p className="text-muted-foreground text-sm">No notes yet.</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-md border">
          {recent.data.map((d) => (
            <li key={d.id}>
              <Link
                to="/d/$docId"
                params={{ docId: String(d.id) }}
                className="flex gap-3 px-3 py-2 outline-none hover:bg-accent focus-visible:bg-accent"
              >
                <DocTypeIcon type={d.type} className="mt-0.5 size-4 text-muted-foreground" />
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="truncate font-medium text-sm">{d.title || "Untitled"}</span>
                  <span className="truncate text-muted-foreground text-xs">
                    {locationLabel({
                      projectName: d.project_name,
                      collectionName: d.collection_name,
                      folder: d.folder,
                    })}
                  </span>
                </div>
                <span
                  className="shrink-0 text-right text-muted-foreground text-xs"
                  title={formatDateTime(d.updated_at, prefs)}
                >
                  {formatRelative(d.updated_at, now)}
                  {d.updated_by && (
                    <span className="block truncate">by {d.updated_by.username}</span>
                  )}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
