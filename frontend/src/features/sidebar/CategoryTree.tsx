import { Link } from "@tanstack/react-router";
import {
  ChevronRightIcon,
  EyeIcon,
  FileTextIcon,
  FolderIcon,
  FolderInputIcon,
  FolderOpenIcon,
  FolderPlusIcon,
  LockIcon,
  MoreHorizontalIcon,
  UsersIcon,
} from "lucide-react";
import {
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { CategoryActionsMenu } from "@/features/categories/CategoryActionsMenu";
import { documentLink, useActiveDocumentId } from "@/features/documents/links";
import { MoveDocumentDialog } from "@/features/documents/MoveDocumentDialog";
import {
  useCategories,
  useCategoryDocuments,
  useRenameCategory,
  useRenameFolder,
} from "@/lib/api/categories";
import { useOtherEditor } from "@/lib/api/locks";
import type { Category, DocumentSummary, UserRef } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { DocumentDndProvider, useDocumentDrag, useDropTarget } from "./document-dnd";
import { useExpandedFolders } from "./expanded";
import { buildFolderTree, type FolderNode, folderAncestors, folderPaths } from "./folder-tree";
import { InlineRename } from "./InlineRename";

interface CategoryTreeProps {
  expanded: ReadonlySet<number>;
  onToggle: (id: number) => void;
  onPrune: (existing: readonly number[]) => void;
  onCreateCategory: () => void;
}

/** The visible categories (owned first), each expandable into its documents. */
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
    <DocumentDndProvider>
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
    </DocumentDndProvider>
  );
}

/** Highlight of the category/folder a dragged document would be dropped into. */
const dropOverClass = "rounded-md bg-sidebar-accent/60 ring-2 ring-sidebar-ring/60";

/**
 * Inline rename of a sidebar row: a click on the name text (or F2 on the
 * row) starts it; a click anywhere else on the row toggles it as before.
 */
function useRowRename(enabled: boolean) {
  const [editing, setEditing] = useState(false);
  const rowRef = useRef<HTMLButtonElement>(null);
  const start = () => setEditing(true);
  return {
    editing,
    start,
    rowRef,
    /** Leaves edit mode; Enter/Escape put focus back on the row. */
    done: (byKeyboard: boolean) => {
      setEditing(false);
      if (byKeyboard) requestAnimationFrame(() => rowRef.current?.focus());
    },
    /** The row button's props: its toggle plus F2. */
    rowProps: (onClick: () => void) => ({
      ref: rowRef,
      onClick,
      onKeyDown: enabled
        ? (e: KeyboardEvent) => {
            if (e.key === "F2") {
              e.preventDefault();
              start();
            }
          }
        : undefined,
    }),
    /** Props of the name <span>: a click on it edits instead of toggling. */
    nameProps: enabled
      ? {
          onClick: (e: MouseEvent) => {
            e.stopPropagation();
            start();
          },
          title: "Click to rename (F2)",
          className: "cursor-text",
        }
      : {},
  };
}

/** What every row inside one category's tree needs to know about it. */
interface CategoryCtx {
  id: number;
  name: string;
  slug: string;
  writable: boolean;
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
  // Dropping anywhere on the category (header or its root-level rows) moves
  // a dragged note to the category root; folders inside take precedence.
  const drop = useDropTarget(
    { categoryId: category.id, folder: "", label: category.name, writable: category.can_write },
    open,
    onToggle,
  );
  const cat: CategoryCtx = {
    id: category.id,
    name: category.name,
    slug: category.slug,
    writable: category.can_write,
  };
  const rename = useRowRename(manage);
  const renameCategory = useRenameCategory();
  const chevron = (
    <ChevronRightIcon
      aria-hidden="true"
      className={cn(
        "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
        open && "rotate-90",
      )}
    />
  );

  return (
    <li {...drop.props} className={cn(drop.isOver && dropOverClass)}>
      <div className="group/cat flex items-center rounded-md hover:bg-sidebar-accent has-focus-visible:bg-sidebar-accent">
        {rename.editing ? (
          <div className="flex h-8 min-w-0 flex-1 items-center gap-1.5 pl-1.5">
            {chevron}
            <InlineRename
              initial={category.name}
              label={`Rename category ${category.name}`}
              maxLength={100}
              errorText="Could not rename the category."
              onCommit={(name) => renameCategory.mutateAsync({ id: category.id, name })}
              onDone={rename.done}
              className="font-medium text-sm"
            />
          </div>
        ) : (
          <button
            type="button"
            aria-expanded={open}
            aria-controls={listId}
            {...rename.rowProps(onToggle)}
            className="flex h-8 min-w-0 flex-1 items-center gap-1.5 rounded-md pl-1.5 text-left font-medium text-sm outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
          >
            {chevron}
            <span {...rename.nameProps} className={cn("truncate", rename.nameProps.className)}>
              {category.name}
            </span>
            {category.shared && (
              <span title={`Shared by ${category.owner_username}`} className="shrink-0">
                <UsersIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                <span className="sr-only">(shared by {category.owner_username})</span>
              </span>
            )}
            {!category.can_read && (
              <span title="View only: titles are visible, content is not" className="shrink-0">
                <EyeIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                <span className="sr-only">(view only)</span>
              </span>
            )}
            <span className="sr-only">
              , {category.document_count} {category.document_count === 1 ? "document" : "documents"}
            </span>
          </button>
        )}
        <div className="grid min-w-8 shrink-0 place-items-center *:col-start-1 *:row-start-1">
          {/* pointer-events-none: while faded out, the count still paints above the
              menu button (opacity < 1 makes it a stacking context) and would eat clicks. */}
          <span
            className={cn(
              "pointer-events-none px-1 text-muted-foreground text-xs tabular-nums transition-opacity",
              manage && hideCount,
            )}
            aria-hidden="true"
          >
            {category.document_count}
          </span>
          {manage && (
            <div className={cn("opacity-0 transition-opacity", revealMenu)}>
              <CategoryActionsMenu category={category} onRename={rename.start} />
            </div>
          )}
        </div>
      </div>
      {open && <DocumentList id={listId} category={cat} count={category.document_count} />}
    </li>
  );
}

function DocumentList({
  id,
  category,
  count,
}: {
  id: string;
  category: CategoryCtx;
  count: number;
}) {
  // Mounted only while the category is expanded, so documents load lazily.
  const docs = useCategoryDocuments(category.id);
  const tree = useMemo(() => (docs.data ? buildFolderTree(docs.data) : null), [docs.data]);
  const folders = useExpandedFolders(category.id);
  const { expandAll, prune } = folders;

  // Forget folders that are gone, once the list has loaded.
  useEffect(() => {
    if (tree) prune(folderPaths(tree));
  }, [tree, prune]);

  // Open the folders above the active document (deep link, or after a move).
  const activeId = useActiveDocumentId();
  const activeFolder = docs.data?.find((d) => d.id === activeId)?.folder;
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
    body = (
      <FolderContents
        node={tree}
        category={category}
        expanded={folders.expanded}
        onToggle={folders.toggle}
        onRenamed={folders.rename}
      />
    );
  }

  return (
    <ul id={id} className="mt-0.5 mb-1 ml-3.5 flex flex-col gap-0.5 border-l pl-2">
      {body}
    </ul>
  );
}

/** A folder's sub-folders (first) and documents, as <li> items. */
interface FolderRowProps {
  category: CategoryCtx;
  expanded: ReadonlySet<string>;
  onToggle: (path: string) => void;
  /** A folder was renamed from one path to another (keeps it expanded). */
  onRenamed: (from: string, to: string) => void;
}

function FolderContents({ node, ...rest }: FolderRowProps & { node: FolderNode }) {
  const { category } = rest;
  return (
    <>
      {node.folders.map((f) => (
        <FolderItem key={f.path} node={f} {...rest} />
      ))}
      {node.docs.map((d) => (
        <DocumentItem key={d.id} doc={d} category={category} />
      ))}
    </>
  );
}

function FolderItem({ node, ...rest }: FolderRowProps & { node: FolderNode }) {
  const { category, expanded, onToggle, onRenamed } = rest;
  const listId = useId();
  const open = expanded.has(node.path);
  const Icon = open ? FolderOpenIcon : FolderIcon;
  const drop = useDropTarget(
    {
      categoryId: category.id,
      folder: node.path,
      label: `${category.name} / ${node.path}`,
      writable: category.writable,
    },
    open,
    () => onToggle(node.path),
  );
  // Folders are implicit, so anyone who can write the category may rename one.
  const rename = useRowRename(category.writable);
  const renameFolder = useRenameFolder();
  const icons = (
    <>
      <ChevronRightIcon
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 transition-transform motion-reduce:transition-none",
          open && "rotate-90",
        )}
      />
      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
    </>
  );
  return (
    <li {...drop.props} className={cn(drop.isOver && dropOverClass)}>
      {rename.editing ? (
        <div className="flex h-7 w-full items-center gap-1.5 px-1.5 text-muted-foreground text-sm">
          {icons}
          <InlineRename
            initial={node.name}
            label={`Rename folder ${node.path}`}
            errorText="Could not rename the folder."
            onCommit={async (name) => {
              const { folder } = await renameFolder.mutateAsync({
                categoryId: category.id,
                folder: node.path,
                name,
              });
              onRenamed(node.path, folder);
            }}
            onDone={rename.done}
          />
        </div>
      ) : (
        <button
          type="button"
          aria-expanded={open}
          aria-controls={listId}
          {...rename.rowProps(() => onToggle(node.path))}
          title={node.path}
          className="flex h-7 w-full items-center gap-1.5 rounded-md px-1.5 text-left text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring"
        >
          {icons}
          <span {...rename.nameProps} className={cn("truncate", rename.nameProps.className)}>
            {node.name}
          </span>
        </button>
      )}
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-0.5 border-l pl-2">
          <FolderContents node={node} {...rest} />
        </ul>
      )}
    </li>
  );
}

function DocumentItem({ doc, category }: { doc: DocumentSummary; category: CategoryCtx }) {
  // Notes in writable categories can be dragged onto another category/folder,
  // or moved with "Move to…" (keyboard, touch screens); not while someone
  // else is editing them (the server would refuse with 423).
  const editor = useOtherEditor(doc.editing);
  const drag = useDocumentDrag(doc, category.writable && !editor);
  return (
    <li className="group/doc relative">
      <Link
        {...documentLink(doc, category.slug)}
        {...drag}
        className={cn(
          "flex h-7 items-center gap-2 rounded-md px-2 text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[dragging=true]:opacity-50 data-[status=active]:bg-sidebar-accent data-[status=active]:font-medium data-[status=active]:text-sidebar-accent-foreground",
          category.writable && "pr-8",
        )}
      >
        <FileTextIcon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="truncate">{doc.title || "Untitled"}</span>
        {editor && (
          <span className="ml-auto shrink-0" title={`${editor.username} is editing`}>
            <LockIcon className="size-3 text-amber-600" aria-hidden="true" />
            <span className="sr-only">{editor.username} is editing</span>
          </span>
        )}
      </Link>
      {category.writable && (
        <div className="absolute inset-y-0 right-0.5 flex items-center opacity-0 transition-opacity group-hover/doc:opacity-100 group-focus-within/doc:opacity-100 group-has-data-[state=open]/doc:opacity-100 pointer-coarse:opacity-100">
          <DocumentRowMenu doc={doc} editor={editor} />
        </div>
      )}
    </li>
  );
}

/** "⋯" menu of a document row in a writable category: Move to… */
function DocumentRowMenu({ doc, editor }: { doc: DocumentSummary; editor: UserRef | null }) {
  const [moving, setMoving] = useState(false);
  const title = doc.title || "Untitled";
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            size="icon-xs"
            className="text-muted-foreground hover:bg-sidebar-border hover:text-sidebar-foreground data-[state=open]:bg-sidebar-border data-[state=open]:text-sidebar-foreground dark:hover:bg-sidebar-border"
            aria-label={`Actions for ${title}`}
          >
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={() => setMoving(true)} disabled={!!editor}>
            <FolderInputIcon /> {editor ? `Move to… (${editor.username} is editing)` : "Move to…"}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <MoveDocumentDialog doc={doc} open={moving} onOpenChange={setMoving} />
    </>
  );
}
