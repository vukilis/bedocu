// /tags: the notes of one tag (AGENTS.md v7.0.0 Tags), filtered by project
// and note type. Tags are picked in the sidebar's Tags panel (or with a
// "#tag" chip), which opens this page on that tag.
import { Link } from "@tanstack/react-router";
import { SettingsIcon } from "lucide-react";
import { useMemo } from "react";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { DOC_TYPES, docTypeInfo } from "@/features/documents/doc-types";
import { documentLink } from "@/features/documents/links";
import { PageTitle } from "@/features/topnav/slot";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import { useProjects } from "@/lib/api/projects";
import { useTagDocuments, useTags } from "@/lib/api/tags";
import type { Preferences, RecentDocument } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";
import { locationLabel } from "@/lib/location-label";
import type { TagsSearch } from "./search";

export function TagsPage({
  search,
  onSearch,
}: {
  search: TagsSearch;
  onSearch: (s: TagsSearch, replace: boolean) => void;
}) {
  const prefs = usePreferences().data;
  const projects = useProjects();
  const projectId = search.project ?? 0;
  const type = search.type ?? null;
  const tag = search.tag ?? "";
  const tags = useTags(type, { projectId });
  const docs = useTagDocuments(tag, type, { projectId });

  const slugs = useMemo(
    () => new Map((projects.data ?? []).map((p) => [p.id, p.slug])),
    [projects.data],
  );
  const count = (tags.data ?? []).find((t) => t.tag === tag)?.count;
  const items = docs.data?.pages.flatMap((p) => p.items ?? []) ?? [];

  const filters = (
    <>
      <Select
        value={String(projectId)}
        onValueChange={(v) => {
          const { project: _p, ...rest } = search;
          const id = Number(v);
          onSearch(id > 0 ? { ...rest, project: id } : rest, true);
        }}
      >
        <SelectTrigger size="sm" className="w-44" aria-label="Project">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="0">All projects</SelectItem>
          {(projects.data ?? []).map((p) => (
            <SelectItem key={p.id} value={String(p.id)}>
              {p.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={type ?? "all"}
        onValueChange={(v) => {
          const { type: _t, ...rest } = search;
          const t = DOC_TYPES.find((d) => d.type === v);
          onSearch(t ? { ...rest, type: t.type } : rest, true);
        }}
      >
        <SelectTrigger size="sm" className="w-44" aria-label="Note type">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="all">All types</SelectItem>
          {DOC_TYPES.map((d) => (
            <SelectItem key={d.type} value={d.type}>
              {d.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </>
  );

  return (
    <div className="mx-auto flex w-full max-w-7xl flex-col gap-6 p-4 md:p-6">
      <PageTitle>Tags</PageTitle>

      <div className="flex flex-wrap items-center gap-2">
        {filters}
        <Button asChild variant="ghost" size="sm" className="ml-auto">
          <Link to="/settings" search={{ tab: "tags" }}>
            <SettingsIcon aria-hidden="true" /> Manage tags
          </Link>
        </Button>
      </div>

      <section aria-labelledby="tag-notes" className="flex min-w-0 flex-col gap-2">
        <h2 id="tag-notes" className="flex min-w-0 items-baseline gap-2 font-semibold text-base">
          {tag ? (
            <>
              <span className="truncate">#{tag}</span>
              {count !== undefined && (
                <span className="shrink-0 font-normal text-muted-foreground text-xs">
                  {count === 1 ? "1 note" : `${count} notes`}
                </span>
              )}
            </>
          ) : (
            "Notes"
          )}
        </h2>
        {!tag ? (
          <p className="rounded-md border border-dashed p-4 text-center text-muted-foreground text-sm">
            Pick a tag in the sidebar's Tags panel to list its notes.
          </p>
        ) : docs.isPending ? (
          <div className="flex flex-col gap-2" role="status" aria-label="Loading">
            <Skeleton className="h-12" />
            <Skeleton className="h-12" />
            <Skeleton className="h-12" />
          </div>
        ) : docs.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(docs.error, "Could not load notes.")}
          </p>
        ) : items.length === 0 ? (
          <p className="rounded-md border border-dashed p-4 text-center text-muted-foreground text-sm">
            No notes with #{tag}
            {projectId || type ? " for these filters" : ""}.
          </p>
        ) : (
          <>
            <ul className="flex flex-col divide-y rounded-md border">
              {items.map((d) => (
                <TagNoteRow key={d.id} doc={d} slug={slugs.get(d.project_id)} prefs={prefs} />
              ))}
            </ul>
            {docs.hasNextPage && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="self-center"
                disabled={docs.isFetchingNextPage}
                onClick={() => void docs.fetchNextPage()}
              >
                {docs.isFetchingNextPage ? "Loading…" : "Load more"}
              </Button>
            )}
          </>
        )}
      </section>
    </div>
  );
}

/** One note: type icon, title, location, last change and who made it. */
function TagNoteRow({
  doc,
  slug,
  prefs,
}: {
  doc: RecentDocument;
  slug: string | undefined;
  prefs: Preferences | undefined;
}) {
  const { Icon, label } = docTypeInfo(doc.type);
  const className = "flex gap-3 px-3 py-2 outline-none hover:bg-accent focus-visible:bg-accent";
  const body = (
    <>
      <Icon aria-label={label} className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate font-medium text-sm">{doc.title || "Untitled"}</span>
        <span className="truncate text-muted-foreground text-xs">
          {locationLabel({
            projectName: doc.project_name,
            collectionName: doc.collection_name,
            folder: doc.folder,
          })}
        </span>
      </div>
      <span className="shrink-0 text-right text-muted-foreground text-xs">
        <span className="font-medium text-foreground/80">Modified</span>{" "}
        {formatDateTime(doc.updated_at, prefs)}
        <span className="block truncate">
          {doc.updated_by ? doc.updated_by.username : "deleted user"}
        </span>
      </span>
    </>
  );
  return (
    <li>
      {slug ? (
        <Link {...documentLink(doc, slug)} className={className}>
          {body}
        </Link>
      ) : (
        <Link to="/d/$docId" params={{ docId: String(doc.id) }} className={className}>
          {body}
        </Link>
      )}
    </li>
  );
}
