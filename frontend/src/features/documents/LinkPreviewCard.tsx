// The link hover card (lazy chunk, see use-link-preview.tsx). Resolves the
// link like the /docs/$ route does (visible projects and their documents,
// else the server's path lookup for old paths) and reads the note through
// the normal document query, so its cache is shared with opening the note.
import { useQuery } from "@tanstack/react-query";
import { Popover as PopoverPrimitive } from "radix-ui";
import { useRef } from "react";
import { Popover, PopoverContent } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { isApiError } from "@/lib/api/client";
import { useCollections } from "@/lib/api/collections";
import {
  documentQueryOptions,
  useResolveDocumentPath,
  viewOnlyDocument,
} from "@/lib/api/documents";
import { useProjectDocuments, useProjects } from "@/lib/api/projects";
import type { DocumentSummary } from "@/lib/api/types";
import { documentSplat, findDocumentAt, parseDocumentPath } from "@/lib/doc-path";
import { locationLabel } from "@/lib/location-label";
import { docTypeInfo } from "./doc-types";
import { parseLinkTarget, previewExcerpt } from "./link-target";

/** The note id a link names; null = no such note (or none visible); undefined = still looking. */
function useLinkedId(href: string): number | null | undefined {
  const target = parseLinkTarget(href);
  const loc = target?.kind === "path" ? parseDocumentPath(target.splat) : null;
  const projects = useProjects();
  const project = loc ? projects.data?.find((p) => p.slug === loc.project) : undefined;
  const docs = useProjectDocuments(project?.id ?? 0, { enabled: project !== undefined });
  const doc = loc ? findDocumentAt(docs.data, loc) : undefined;
  const missing = loc !== null && projects.isSuccess && (!project || (docs.isSuccess && !doc));
  const old = useResolveDocumentPath(loc ? documentSplat(loc) : "", missing);

  if (target?.kind === "id") return target.id;
  if (!loc) return null;
  if (doc) return doc.id;
  if (projects.isError || docs.isError) return null;
  if (!missing) return undefined;
  if (old.isPending) return undefined;
  return old.data?.id ?? null;
}

function Location({ summary }: { summary: DocumentSummary }) {
  const projects = useProjects();
  const collections = useCollections(summary.project_id, {
    enabled: summary.collection_id !== null,
  });
  const label = locationLabel({
    projectName: projects.data?.find((p) => p.id === summary.project_id)?.name,
    collectionName: collections.data?.find((c) => c.id === summary.collection_id)?.name,
    folder: summary.folder,
  });
  return label ? <p className="truncate text-muted-foreground text-xs">{label}</p> : null;
}

function Header({ summary }: { summary: DocumentSummary }) {
  const { Icon, label } = docTypeInfo(summary.type);
  return (
    <div className="flex min-w-0 items-start gap-2">
      <Icon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-label={label} />
      <div className="flex min-w-0 flex-col">
        <p className="truncate font-medium">{summary.title || "Untitled"}</p>
        <Location summary={summary} />
      </div>
    </div>
  );
}

function Message({ children }: { children: string }) {
  return <p className="text-muted-foreground">{children}</p>;
}

function Body({ href }: { href: string }) {
  const id = useLinkedId(href);
  const doc = useQuery({ ...documentQueryOptions(id ?? 0), enabled: typeof id === "number" });

  if (id === null) return <Message>Not found</Message>;
  if (id === undefined || doc.isPending) {
    return (
      <div className="flex flex-col gap-2">
        <Skeleton className="h-4 w-2/3" />
        <Skeleton className="h-3 w-1/2" />
        <Skeleton className="h-3 w-full" />
      </div>
    );
  }
  if (doc.isError) {
    const viewOnly = viewOnlyDocument(doc.error);
    if (viewOnly) {
      return (
        <div className="flex flex-col gap-2">
          <Header summary={viewOnly} />
          <Message>No access to the content</Message>
        </div>
      );
    }
    const status = isApiError(doc.error) ? doc.error.status : 0;
    return <Message>{status === 404 || status === 403 ? "Not found" : "Could not load"}</Message>;
  }
  const lines = previewExcerpt(doc.data.content, doc.data.title);
  return (
    <div className="flex flex-col gap-2">
      <Header summary={doc.data} />
      {lines.length > 0 ? (
        <div className="flex flex-col gap-1 text-muted-foreground text-xs leading-relaxed">
          {lines.map((l, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: static list, lines may repeat
            <p key={i} className="line-clamp-2">
              {l}
            </p>
          ))}
        </div>
      ) : (
        <p className="text-muted-foreground text-xs italic">Empty note</p>
      )}
    </div>
  );
}

export default function LinkPreviewCard({
  anchor,
  href,
  onPointerEnter,
  onPointerLeave,
  onClose,
}: {
  anchor: HTMLAnchorElement;
  href: string;
  onPointerEnter: () => void;
  onPointerLeave: () => void;
  onClose: () => void;
}) {
  const anchorRef = useRef<HTMLElement>(anchor);
  anchorRef.current = anchor;
  return (
    <Popover
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <PopoverPrimitive.Anchor virtualRef={anchorRef} />
      <PopoverContent
        side="bottom"
        align="start"
        className="w-80 p-3 text-sm"
        role="tooltip"
        // A hover card: the focus stays on the page (and on a focused link).
        onOpenAutoFocus={(e) => e.preventDefault()}
        onCloseAutoFocus={(e) => e.preventDefault()}
        onPointerEnter={onPointerEnter}
        onPointerLeave={onPointerLeave}
      >
        <Body href={href} />
      </PopoverContent>
    </Popover>
  );
}
