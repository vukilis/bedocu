import { Link, useParams } from "@tanstack/react-router";
import {
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  FolderOpenIcon,
  FolderPlusIcon,
  UsersIcon,
} from "lucide-react";
import { type ReactNode, useEffect, useId, useMemo } from "react";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { CategoryActionsMenu } from "@/features/categories/CategoryActionsMenu";
import { useCategories, useCategoryDocuments } from "@/lib/api/categories";
import type { Category, DocumentSummary } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { useExpandedFolders } from "./expanded";
import { buildFolderTree, type FolderNode, folderAncestors, folderPaths } from "./folder-tree";

interface CategoryTreeProps {
  expanded: ReadonlySet<number>;
  onToggle: (id: number) => void;
  onPrune: (existing: readonly number[]) => void;
  onCreateCategory: () => void;
}

/** The readable categories (owned first), each expandable into its documents. */
export function CategoryTree({ expanded, onToggle, onPrune, onCreateCategory }: CategoryTreeProps) {
  const categories = useCategories();
  const data = categories.data;

  useEffect(() => {
    if (data) onPrune(data.map((c) => c.id));
  }, [data, onPrune]);

  if (categories.isPending) {
    return (
      <div className="flex flex-col gap-1 p-2" role="status" aria-label="Loading categories">
        {["w-3/4", "w-1/2", "w-4/5", "w-2/5"].map((w) => (
          <div key={w} className="flex h-8 items-center gap-2 px-2">
            <Skeleton className="size-4" />
            <Skeleton className={cn("h-4", w)} />
          </div>
        ))}
      </div>
    );
  }

  if (categories.isError) {
    return (
      <div className="flex flex-col items-start gap-2 p-4 text-sm" role="alert">
        <p className="text-muted-foreground">Could not load categories.</p>
        <Button variant="outline" size="sm" onClick={() => categories.refetch()}>
          Try again
        </Button>
      </div>
    );
  }

  if (categories.data.length === 0) {
    return (
      <div className="flex flex-col items-center gap-3 px-4 py-10 text-center">
        <FolderPlusIcon className="size-8 text-muted-foreground" aria-hidden="true" />
        <div className="flex flex-col gap-1">
          <p className="font-medium text-sm">No categories yet</p>
          <p className="text-muted-foreground text-xs">Categories group your documents.</p>
        </div>
        <Button size="sm" variant="outline" onClick={onCreateCategory}>
          Create category
        </Button>
      </div>
    );
  }

  return (
    <ul className="flex flex-col gap-0.5 p-2">
      {categories.data.map((c) => (
        <CategoryItem
          key={c.id}
          category={c}
          open={expanded.has(c.id)}
          onToggle={() => onToggle(c.id)}
        />
      ))}
    </ul>
  );
}

function CategoryItem({
  category,
  open,
  onToggle,
}: {
  category: Category;
  open: boolean;
  onToggle: () => void;
}) {
  const listId = useId();
  const manage = category.can_manage;
  // Count and the "⋯" menu share one slot: the count gives way to the menu on
  // hover/focus (touch screens have no hover, so the menu is always shown there).
  const revealMenu =
    "group-hover/cat:opacity-100 group-focus-within/cat:opacity-100 group-has-data-[state=open]/cat:opacity-100 pointer-coarse:opacity-100";
  const hideCount =
    "group-hover/cat:opacity-0 group-focus-within/cat:opacity-0 group-has-data-[state=open]/cat:opacity-0 pointer-coarse:opacity-0";

  return (
    <li>
      <div className="group/cat flex items-center rounded-md hover:bg-sidebar-accent has-focus-visible:bg-sidebar-accent">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={listId}
          onClick={onToggle}
          className="flex h-8 min-w-0 flex-1 items-center gap-1.5 rounded-md pl-1.5 text-left font-medium text-sm outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
        >
          <ChevronRightIcon
            aria-hidden="true"
            className={cn(
              "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
              open && "rotate-90",
            )}
          />
          <span className="truncate">{category.name}</span>
          {category.shared && (
            <span title={`Shared by ${category.owner_username}`} className="shrink-0">
              <UsersIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />
              <span className="sr-only">(shared by {category.owner_username})</span>
            </span>
          )}
          <span className="sr-only">
            , {category.document_count} {category.document_count === 1 ? "document" : "documents"}
          </span>
        </button>
        <div className="grid min-w-7 shrink-0 place-items-center pr-0.5 *:col-start-1 *:row-start-1">
          <span
            className={cn(
              "px-1 text-muted-foreground text-xs tabular-nums transition-opacity",
              manage && hideCount,
            )}
            aria-hidden="true"
          >
            {category.document_count}
          </span>
          {manage && (
            <div className={cn("opacity-0 transition-opacity", revealMenu)}>
              <CategoryActionsMenu category={category} />
            </div>
          )}
        </div>
      </div>
      {open && (
        <DocumentList id={listId} categoryId={category.id} count={category.document_count} />
      )}
    </li>
  );
}

function DocumentList({
  id,
  categoryId,
  count,
}: {
  id: string;
  categoryId: number;
  count: number;
}) {
  // Mounted only while the category is expanded, so documents load lazily.
  const docs = useCategoryDocuments(categoryId);
  const tree = useMemo(() => (docs.data ? buildFolderTree(docs.data) : null), [docs.data]);
  const folders = useExpandedFolders(categoryId);
  const { expandAll, prune } = folders;

  // Forget folders that are gone, once the list has loaded.
  useEffect(() => {
    if (tree) prune(folderPaths(tree));
  }, [tree, prune]);

  // Open the folders above the active document (deep link, or after a move).
  const { docId } = useParams({ strict: false });
  const activeFolder = docs.data?.find((d) => String(d.id) === docId)?.folder;
  useEffect(() => {
    if (activeFolder) expandAll(folderAncestors(activeFolder));
  }, [activeFolder, expandAll]);

  let body: ReactNode;
  if (docs.isPending) {
    body = Array.from({ length: Math.min(Math.max(count, 1), 3) }, (_, i) => (
      // biome-ignore lint/suspicious/noArrayIndexKey: static placeholders
      <li key={i} className="flex h-7 items-center gap-2 px-2">
        <Skeleton className="size-3.5" />
        <Skeleton className="h-3.5 w-3/4" />
      </li>
    ));
  } else if (docs.isError) {
    body = (
      <li className="flex items-center gap-2 px-2 py-1 text-muted-foreground text-xs" role="alert">
        Could not load documents.
        <button
          type="button"
          className="underline underline-offset-2 hover:text-foreground"
          onClick={() => docs.refetch()}
        >
          Retry
        </button>
      </li>
    );
  } else if (!tree || docs.data.length === 0) {
    body = <li className="px-2 py-1 text-muted-foreground text-xs">No documents</li>;
  } else {
    body = <FolderContents node={tree} expanded={folders.expanded} onToggle={folders.toggle} />;
  }

  return (
    <ul id={id} className="mt-0.5 mb-1 ml-3.5 flex flex-col gap-0.5 border-l pl-2">
      {body}
    </ul>
  );
}

/** A folder's sub-folders (first) and documents, as <li> items. */
function FolderContents({
  node,
  expanded,
  onToggle,
}: {
  node: FolderNode;
  expanded: ReadonlySet<string>;
  onToggle: (path: string) => void;
}) {
  return (
    <>
      {node.folders.map((f) => (
        <FolderItem key={f.path} node={f} expanded={expanded} onToggle={onToggle} />
      ))}
      {node.docs.map((d) => (
        <DocumentItem key={d.id} doc={d} />
      ))}
    </>
  );
}

function FolderItem({
  node,
  expanded,
  onToggle,
}: {
  node: FolderNode;
  expanded: ReadonlySet<string>;
  onToggle: (path: string) => void;
}) {
  const listId = useId();
  const open = expanded.has(node.path);
  const Icon = open ? FolderOpenIcon : FolderIcon;
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={listId}
        onClick={() => onToggle(node.path)}
        title={node.path}
        className="flex h-7 w-full items-center gap-1.5 rounded-md px-1.5 text-left text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring"
      >
        <ChevronRightIcon
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 transition-transform motion-reduce:transition-none",
            open && "rotate-90",
          )}
        />
        <Icon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="truncate">{node.name}</span>
      </button>
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-0.5 border-l pl-2">
          <FolderContents node={node} expanded={expanded} onToggle={onToggle} />
        </ul>
      )}
    </li>
  );
}

function DocumentItem({ doc }: { doc: DocumentSummary }) {
  return (
    <li>
      <Link
        to="/d/$docId"
        params={{ docId: String(doc.id) }}
        className="flex h-7 items-center gap-2 rounded-md px-2 text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[status=active]:bg-sidebar-accent data-[status=active]:font-medium data-[status=active]:text-sidebar-accent-foreground"
      >
        <FileTextIcon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="truncate">{doc.title || "Untitled"}</span>
      </Link>
    </li>
  );
}
