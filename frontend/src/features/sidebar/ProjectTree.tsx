import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import BriefcaseIcon from "lucide-react/icons/briefcase";
import ChevronRightIcon from "lucide-react/icons/chevron-right";
import MoreHorizontalIcon from "lucide-react/icons/ellipsis";
import EyeIcon from "lucide-react/icons/eye";
import FilePlusIcon from "lucide-react/icons/file-plus";
import FolderIcon from "lucide-react/icons/folder";
import FolderInputIcon from "lucide-react/icons/folder-input";
import FolderOpenIcon from "lucide-react/icons/folder-open";
import FolderPlusIcon from "lucide-react/icons/folder-plus";
import LayersIcon from "lucide-react/icons/layers";
import LockIcon from "lucide-react/icons/lock";
import UsersIcon from "lucide-react/icons/users";
import {
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  useContext,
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
import { DocTypeIcon } from "@/features/documents/DocTypeBadge";
import { useActiveDocumentId } from "@/features/documents/links";
import { MoveDocumentDialog } from "@/features/documents/MoveDocumentDialog";
import type { DocumentSearch } from "@/features/documents/split";
import { useSplitDocLink } from "@/features/documents/split-nav";
import { ProjectActionsMenu } from "@/features/projects/ProjectActionsMenu";
import { useTabs } from "@/features/tabs/store";
import { useMe } from "@/lib/api/auth";
import { useCollections, useCreateCollection, useRenameCollection } from "@/lib/api/collections";
import { useOtherEditor } from "@/lib/api/locks";
import {
  useProjectDocuments,
  useProjects,
  useRenameFolder,
  useRenameProject,
} from "@/lib/api/projects";
import type { DocType, DocumentSummary, Project, UserRef } from "@/lib/api/types";
import { formatCombo, matchesCombo } from "@/lib/shortcuts";
import { useShortcuts } from "@/lib/use-shortcuts";
import { cn } from "@/lib/utils";
import { CollectionActionsMenu, FolderActionsMenu } from "./CollectionActionsMenu";
import {
  DocumentDndProvider,
  useCollectionDrag,
  useDocumentDrag,
  useDropTarget,
  useFolderDrag,
} from "./document-dnd";
import { moveExpandedFolder, useExpandedTree } from "./expanded";
import { joinFolder } from "./folder-move";
import {
  buildProjectTree,
  type CollectionNode,
  filterTreeByType,
  nodeEditors,
  type TreeNode,
  treeAncestors,
  treeKey,
  treeKeys,
} from "./folder-tree";
import { InlineRename } from "./InlineRename";
import { locationColorClass, locationIcon } from "./location-icons";
import { TypeFilterContext } from "./type-filter";

interface ProjectTreeProps {
  /** Show only notes of this type (null = all). */
  typeFilter?: DocType | null;
  expanded: ReadonlySet<number>;
  onToggle: (id: number) => void;
  onPrune: (existing: readonly number[]) => void;
  onCreateProject: () => void;
}

/** The visible projects (owned first), each expandable into its documents. */
export function ProjectTree({
  expanded,
  onToggle,
  onPrune,
  onCreateProject,
  typeFilter = null,
}: ProjectTreeProps) {
  const projects = useProjects();
  const data = projects.data;

  useEffect(() => {
    if (data) onPrune(data.map((c) => c.id));
  }, [data, onPrune]);

  if (projects.isPending) {
    return (
      <div className="flex flex-col gap-1 p-2" role="status" aria-label="Loading projects">
        {["w-3/4", "w-1/2", "w-4/5", "w-2/5"].map((w) => (
          <div key={w} className="flex h-(--sidebar-head) items-center gap-2 px-2">
            <Skeleton className="size-4" />
            <Skeleton className={cn("h-4", w)} />
          </div>
        ))}
      </div>
    );
  }

  if (projects.isError) {
    return (
      <div className="flex flex-col items-start gap-2 p-4 text-sm" role="alert">
        <p className="text-muted-foreground">Could not load projects.</p>
        <Button variant="outline" size="sm" onClick={() => projects.refetch()}>
          Try again
        </Button>
      </div>
    );
  }

  if (projects.data.length === 0) {
    return (
      <div className="flex flex-col items-center gap-3 px-4 py-10 text-center">
        <FolderPlusIcon className="size-8 text-muted-foreground" aria-hidden="true" />
        <div className="flex flex-col gap-1">
          <p className="font-medium text-sm">No projects yet</p>
          <p className="text-muted-foreground text-xs">Projects group your documents.</p>
        </div>
        <Button size="sm" variant="outline" onClick={onCreateProject}>
          Create project
        </Button>
      </div>
    );
  }

  return (
    <TypeFilterContext.Provider value={typeFilter}>
      <DocumentDndProvider>
        <ul className="flex flex-col gap-(--sidebar-gap) px-2 pt-0.5 pb-2">
          {projects.data.map((c) => (
            <ProjectItem
              key={c.id}
              project={c}
              open={expanded.has(c.id)}
              onToggle={() => onToggle(c.id)}
            />
          ))}
        </ul>
      </DocumentDndProvider>
    </TypeFilterContext.Provider>
  );
}

/** Highlight of the project/folder a dragged document would be dropped into. */
const dropOverClass = "rounded-md bg-sidebar-accent/60 ring-2 ring-sidebar-ring/60";

/**
 * Inline rename of a sidebar row: a click on the name text (or F2 on the
 * row) starts it; a click anywhere else on the row toggles it as before.
 */
function useRowRename(enabled: boolean) {
  const renameKey = useShortcuts().rename;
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
    /** The row button's props: its toggle plus the rename shortcut (F2). */
    rowProps: (onClick: () => void) => ({
      ref: rowRef,
      onClick,
      onKeyDown: enabled
        ? (e: KeyboardEvent) => {
            if (matchesCombo(e, renameKey)) {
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
          title: renameKey ? `Click to rename (${formatCombo(renameKey)})` : "Click to rename",
          className: "cursor-text",
        }
      : {},
  };
}

/** What every row inside one project's tree needs to know about it. */
interface ProjectCtx {
  id: number;
  name: string;
  slug: string;
  /** Write access at the project root (notes there, collections, templates). */
  writable: boolean;
  /** Manage at the root (owner, admin, manage entry): permissions and appearance. */
  manage: boolean;
}

/** Shows a row's "⋯" menu on hover/focus (always on touch screens, which have no hover). */
const revealRowMenu =
  "absolute inset-y-0 right-0.5 flex items-center opacity-0 transition-opacity group-hover/row:opacity-100 group-focus-within/row:opacity-100 group-has-data-[state=open]/row:opacity-100 pointer-coarse:opacity-100";

/** Row button of a collection or folder. */
const nodeRowClass =
  "flex h-(--sidebar-row) w-full items-center gap-1.5 rounded-md px-1.5 text-left text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[dragging=true]:opacity-50";

function ProjectItem({
  project,
  open,
  onToggle,
}: {
  project: Project;
  open: boolean;
  onToggle: () => void;
}) {
  const listId = useId();
  // Rename and delete stay with the owner and admins; managers get Settings….
  const canRename = project.can_rename;
  const hasMenu = canRename || project.can_manage || project.can_write;
  // Count and the "⋯" menu share one slot: the count gives way to the menu on
  // hover/focus (touch screens have no hover, so the menu is always shown there).
  const revealMenu =
    "group-hover/cat:opacity-100 group-focus-within/cat:opacity-100 group-has-data-[state=open]/cat:opacity-100 pointer-coarse:opacity-100";
  const hideCount =
    "group-hover/cat:opacity-0 group-focus-within/cat:opacity-0 group-has-data-[state=open]/cat:opacity-0 pointer-coarse:opacity-0";
  // Dropping anywhere on the project (header or its root-level rows) moves
  // a dragged note to the project root, or a dragged collection into the
  // project; collections and folders inside take precedence for notes.
  const drop = useDropTarget(
    {
      projectId: project.id,
      collectionId: null,
      folder: "",
      label: project.name,
      writable: project.can_write,
    },
    open,
    onToggle,
  );
  const cat: ProjectCtx = {
    id: project.id,
    name: project.name,
    slug: project.slug,
    writable: project.can_write,
    manage: project.can_manage,
  };
  const rename = useRowRename(canRename);
  const renameProject = useRenameProject();
  // An input row for a new collection, from the "⋯" menu's New → Collection.
  const [creating, setCreating] = useState(false);
  const chevron = (
    <ChevronRightIcon
      aria-hidden="true"
      className={cn(
        "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
        open && "rotate-90",
      )}
    />
  );
  const ProjectIcon = locationIcon(project.icon, BriefcaseIcon);
  const icon = (
    <ProjectIcon
      className={cn(
        "size-4 shrink-0",
        locationColorClass(project.color) || "text-muted-foreground",
      )}
      aria-hidden="true"
    />
  );

  return (
    <li {...drop.props} className={cn(drop.isOver && dropOverClass)}>
      <div className="group/cat flex items-center rounded-md hover:bg-sidebar-accent has-focus-visible:bg-sidebar-accent">
        {rename.editing ? (
          <div className="flex h-(--sidebar-head) min-w-0 flex-1 items-center gap-1.5 pl-1.5">
            {chevron}
            {icon}
            <InlineRename
              initial={project.name}
              label={`Rename project ${project.name}`}
              maxLength={100}
              errorText="Could not rename the project."
              onCommit={(name) => renameProject.mutateAsync({ id: project.id, name })}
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
            className="flex h-(--sidebar-head) min-w-0 flex-1 items-center gap-1.5 rounded-md pl-1.5 text-left font-medium text-sm outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring"
          >
            {chevron}
            {icon}
            <span {...rename.nameProps} className={cn("truncate", rename.nameProps.className)}>
              {project.name}
            </span>
            {project.shared && (
              <span title={`Shared by ${project.owner_username}`} className="shrink-0">
                <UsersIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                <span className="sr-only">(shared by {project.owner_username})</span>
              </span>
            )}
            {!project.can_read_any && (
              <span title="View only: titles are visible, content is not" className="shrink-0">
                <EyeIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                <span className="sr-only">(view only)</span>
              </span>
            )}
            <span className="sr-only">
              , {project.document_count} {project.document_count === 1 ? "document" : "documents"}
            </span>
          </button>
        )}
        <div className="grid min-w-8 shrink-0 place-items-center *:col-start-1 *:row-start-1">
          {/* pointer-events-none: while faded out, the count still paints above the
              menu button (opacity < 1 makes it a stacking context) and would eat clicks. */}
          <span
            className={cn(
              "pointer-events-none px-1 text-muted-foreground text-xs tabular-nums transition-opacity",
              hasMenu && hideCount,
            )}
            aria-hidden="true"
          >
            {project.document_count}
          </span>
          {hasMenu && (
            <div className={cn("opacity-0 transition-opacity", revealMenu)}>
              <ProjectActionsMenu
                project={project}
                onRename={rename.start}
                onNewCollection={() => {
                  setCreating(true);
                  if (!open) onToggle();
                }}
              />
            </div>
          )}
        </div>
      </div>
      {open && (
        <DocumentList
          id={listId}
          project={cat}
          count={project.document_count}
          creating={creating}
          onCreatingDone={() => setCreating(false)}
        />
      )}
    </li>
  );
}

function DocumentList({
  id,
  project,
  count,
  creating,
  onCreatingDone,
}: {
  id: string;
  project: ProjectCtx;
  count: number;
  /** Show the new-collection input row. */
  creating: boolean;
  onCreatingDone: () => void;
}) {
  // Mounted only while the project is expanded, so documents and
  // collections load lazily.
  const docs = useProjectDocuments(project.id);
  const collections = useCollections(project.id);
  const tree = useMemo(
    () => (docs.data ? buildProjectTree(docs.data, collections.data) : null),
    [docs.data, collections.data],
  );
  const typeFilter = useContext(TypeFilterContext);
  const shown = useMemo(() => tree && filterTreeByType(tree, typeFilter), [tree, typeFilter]);
  const loaded = tree !== null && !collections.isPending;
  const expanded = useExpandedTree(project.id);
  const { expandAll, prune } = expanded;

  // Forget collections and folders that are gone, once both lists have loaded.
  useEffect(() => {
    if (tree && loaded) prune(treeKeys(tree));
  }, [tree, loaded, prune]);

  // Open the collection and folders above the active document (deep link, or after a move).
  const activeId = useActiveDocumentId();
  const active = docs.data?.find((d) => d.id === activeId);
  const activeKeys = active ? treeAncestors(active.collection_id, active.folder).join("\n") : "";
  useEffect(() => {
    if (activeKeys) expandAll(activeKeys.split("\n"));
  }, [activeKeys, expandAll]);

  const createCollection = useCreateCollection();
  const newRow = creating && (
    <li className="flex h-(--sidebar-row) items-center gap-1.5 px-1.5 text-muted-foreground text-sm">
      <LayersIcon className="size-3.5 shrink-0" aria-hidden="true" />
      <InlineRename
        initial=""
        label={`New collection in ${project.name}`}
        maxLength={100}
        errorText="Could not create the collection."
        onCommit={async (name) => {
          const c = await createCollection.mutateAsync({ projectId: project.id, name });
          expanded.expand(treeKey(c.id));
        }}
        onDone={onCreatingDone}
      />
    </li>
  );

  let body: ReactNode;
  if (docs.isPending || (collections.isPending && !creating)) {
    body = Array.from({ length: Math.min(Math.max(count, 1), 3) }, (_, i) => (
      // biome-ignore lint/suspicious/noArrayIndexKey: static placeholders
      <li key={i} className="flex h-(--sidebar-row) items-center gap-2 px-2">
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
  } else if (!shown || (shown.docs.length === 0 && shown.collections.length === 0 && !creating)) {
    body = (
      <li className="px-2 py-1 text-muted-foreground text-xs">
        {typeFilter && tree && tree.docs.length > 0 ? "No matching notes" : "No documents"}
      </li>
    );
  } else {
    const rowProps = {
      project,
      writable: project.writable,
      expanded: expanded.expanded,
      onToggle: expanded.toggle,
      onRenamed: expanded.rename,
    };
    body = (
      <>
        {shown.docs.map((d) => (
          <DocumentItem key={d.id} doc={d} slug={project.slug} />
        ))}
        {shown.collections.map((c) => (
          <CollectionItem key={c.key} node={c} {...rowProps} />
        ))}
        {newRow}
      </>
    );
  }

  return (
    <ul id={id} className="mt-0.5 mb-1 ml-3.5 flex flex-col gap-(--sidebar-gap) border-l pl-2">
      {body}
    </ul>
  );
}

/** What collection and folder rows share. */
interface NodeRowProps {
  project: ProjectCtx;
  /**
   * Effective write access inside the collection (a collection override may
   * narrow or widen the project's); folders inherit it.
   */
  writable: boolean;
  expanded: ReadonlySet<string>;
  onToggle: (key: string) => void;
  /** A folder's key changed by a rename (keeps it and its sub-folders expanded). */
  onRenamed: (from: string, to: string) => void;
}

/**
 * Input row for a new folder (New → Folder / Subfolder). Folders are
 * implicit (one exists while it holds a note), so the name leads to a new
 * note there: /new with the folder filled in.
 */
function NewFolderRow({
  project,
  node,
  onDone,
}: {
  project: ProjectCtx;
  node: TreeNode;
  onDone: () => void;
}) {
  const navigate = useNavigate();
  const where = node.folder ? `folder ${node.folder}` : `collection ${node.name}`;
  return (
    <li className="flex h-(--sidebar-row) items-center gap-1.5 px-1.5 text-muted-foreground text-sm">
      <FolderPlusIcon className="size-3.5 shrink-0" aria-hidden="true" />
      <InlineRename
        initial=""
        label={`New folder in ${where}`}
        maxLength={200}
        errorText="Could not open the new note."
        onCommit={(name) =>
          navigate({
            to: "/new",
            search: {
              project: project.id,
              collection: node.collectionId,
              folder: joinFolder(node.folder, name),
            },
          })
        }
        onDone={onDone}
      />
    </li>
  );
}

/** A collection's or folder's sub-folders (first) and documents, as <li> items. */
function NodeContents({
  node,
  creatingFolder,
  onCreatingDone,
  ...rest
}: NodeRowProps & { node: TreeNode; creatingFolder: boolean; onCreatingDone: () => void }) {
  const newRow = creatingFolder && (
    <NewFolderRow project={rest.project} node={node} onDone={onCreatingDone} />
  );
  if (node.folders.length === 0 && node.docs.length === 0) {
    return newRow || <li className="px-2 py-1 text-muted-foreground text-xs">Empty</li>;
  }
  return (
    <>
      {newRow}
      {node.folders.map((f) => (
        <FolderItem key={f.key} node={f} {...rest} />
      ))}
      {node.docs.map((d) => (
        <DocumentItem key={d.id} doc={d} slug={rest.project.slug} />
      ))}
    </>
  );
}

/**
 * The New → Folder input row of a collection or folder: start() shows it
 * (opening the node first).
 */
function useNewFolder(open: boolean, toggle: () => void) {
  const [creating, setCreating] = useState(false);
  return {
    creating,
    start: () => {
      setCreating(true);
      if (!open) toggle();
    },
    done: () => setCreating(false),
  };
}

/** Chevron + type icon of a collection or folder row. */
function NodeIcons({ open, icon }: { open: boolean; icon: ReactNode }) {
  return (
    <>
      <ChevronRightIcon
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 transition-transform motion-reduce:transition-none",
          open && "rotate-90",
        )}
      />
      {icon}
    </>
  );
}

function CollectionItem({ node, ...props }: NodeRowProps & { node: CollectionNode }) {
  const { project, expanded, onToggle } = props;
  const listId = useId();
  const open = expanded.has(node.key);
  const { collection } = node;
  // Effective access inside the collection; a node known only from a note's
  // dir (no list row yet) falls back to the project root's.
  const writable = collection?.can_write ?? project.writable;
  const rest = { ...props, writable };
  const drop = useDropTarget(
    {
      projectId: project.id,
      collectionId: node.collectionId,
      folder: "",
      label: `${project.name} / ${node.name}`,
      writable,
    },
    open,
    () => onToggle(node.key),
  );
  // Anyone who can write the project root manages its collections (rename,
  // move, delete); notes and folders inside follow the collection's access.
  // A node without a list row has no actions.
  const manage = project.writable && collection !== null;
  // Permissions and appearance: managers of the project root or of the collection.
  const managePermissions = project.manage || (collection?.can_manage ?? false);
  const hasMenu = collection !== null && (manage || writable || managePermissions);
  const rename = useRowRename(manage);
  const renameCollection = useRenameCollection();
  const drag = useCollectionDrag(collection, manage && !rename.editing);
  const newFolder = useNewFolder(open, () => onToggle(node.key));
  const CollectionIcon = locationIcon(collection?.icon, LayersIcon);
  const icons = (
    <NodeIcons
      open={open}
      icon={
        <CollectionIcon
          className={cn("size-3.5 shrink-0", locationColorClass(collection?.color))}
          aria-hidden="true"
        />
      }
    />
  );
  return (
    <li {...drop.props} className={cn(drop.isOver && dropOverClass)}>
      {rename.editing ? (
        <div className="flex h-(--sidebar-row) w-full items-center gap-1.5 px-1.5 text-muted-foreground text-sm">
          {icons}
          <InlineRename
            initial={node.name}
            label={`Rename collection ${node.name}`}
            maxLength={100}
            errorText="Could not rename the collection."
            onCommit={(name) => renameCollection.mutateAsync({ id: node.collectionId, name })}
            onDone={rename.done}
          />
        </div>
      ) : (
        <div className="group/row relative">
          <button
            type="button"
            aria-expanded={open}
            aria-controls={listId}
            {...rename.rowProps(() => onToggle(node.key))}
            {...drag}
            className={cn(nodeRowClass, "font-medium", hasMenu && "pr-8")}
          >
            {icons}
            <span {...rename.nameProps} className={cn("truncate", rename.nameProps.className)}>
              {node.name}
            </span>
          </button>
          {hasMenu && (
            <div className={revealRowMenu}>
              <CollectionActionsMenu
                collection={collection}
                canWrite={writable}
                canManage={manage}
                canManagePermissions={managePermissions}
                onRename={rename.start}
                onNewFolder={newFolder.start}
              />
            </div>
          )}
        </div>
      )}
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-(--sidebar-gap) border-l pl-2">
          <NodeContents
            node={node}
            creatingFolder={newFolder.creating}
            onCreatingDone={newFolder.done}
            {...rest}
          />
        </ul>
      )}
    </li>
  );
}

function FolderItem({ node, ...rest }: NodeRowProps & { node: TreeNode }) {
  const { project, writable, expanded, onToggle, onRenamed } = rest;
  const listId = useId();
  const open = expanded.has(node.key);
  const Icon = open ? FolderOpenIcon : FolderIcon;
  const drop = useDropTarget(
    {
      projectId: project.id,
      collectionId: node.collectionId,
      folder: node.folder,
      label: `${project.name} / ${node.folder}`,
      writable,
    },
    open,
    () => onToggle(node.key),
  );
  // Folders are implicit, so anyone who can write the collection may rename or move one.
  const rename = useRowRename(writable);
  const renameFolder = useRenameFolder();
  const newFolder = useNewFolder(open, () => onToggle(node.key));
  // Moving a folder another user edits a note in is refused (423).
  const me = useMe().data;
  const editor = nodeEditors(node).find((u) => u.id !== me?.id) ?? null;
  const drag = useFolderDrag(
    { projectId: project.id, collectionId: node.collectionId, folder: node.folder },
    writable && !rename.editing && !editor,
  );
  const icons = (
    <NodeIcons open={open} icon={<Icon className="size-3.5 shrink-0" aria-hidden="true" />} />
  );
  return (
    <li {...drop.props} className={cn(drop.isOver && dropOverClass)}>
      {rename.editing ? (
        <div className="flex h-(--sidebar-row) w-full items-center gap-1.5 px-1.5 text-muted-foreground text-sm">
          {icons}
          <InlineRename
            initial={node.name}
            label={`Rename folder ${node.folder}`}
            errorText="Could not rename the folder."
            onCommit={async (name) => {
              const { folder } = await renameFolder.mutateAsync({
                projectId: project.id,
                collectionId: node.collectionId,
                folder: node.folder,
                name,
              });
              onRenamed(node.key, treeKey(node.collectionId, folder));
            }}
            onDone={rename.done}
          />
        </div>
      ) : (
        <div className="group/row relative">
          <button
            type="button"
            aria-expanded={open}
            aria-controls={listId}
            {...rename.rowProps(() => onToggle(node.key))}
            {...drag}
            title={node.folder}
            className={cn(nodeRowClass, writable && "pr-8")}
          >
            {icons}
            <span {...rename.nameProps} className={cn("truncate", rename.nameProps.className)}>
              {node.name}
            </span>
          </button>
          {writable && (
            <div className={revealRowMenu}>
              <FolderActionsMenu
                projectId={project.id}
                collectionId={node.collectionId}
                folder={node.folder}
                editor={editor}
                onRename={rename.start}
                onNewFolder={newFolder.start}
                onMoved={(res) =>
                  // Keep it (and its sub-folders) expanded where it landed.
                  moveExpandedFolder(
                    { projectId: project.id, key: node.key },
                    { projectId: res.project_id, key: treeKey(res.collection_id, res.folder) },
                  )
                }
              />
            </div>
          )}
        </div>
      )}
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-(--sidebar-gap) border-l pl-2">
          <NodeContents
            node={node}
            creatingFolder={newFolder.creating}
            onCreatingDone={newFolder.done}
            {...rest}
          />
        </ul>
      )}
    </li>
  );
}

function DocumentItem({ doc, slug }: { doc: DocumentSummary; slug: string }) {
  // Notes the user can write (effective access at their location) can be
  // dragged onto another project/folder, or moved with "Move to…" (keyboard,
  // touch screens); not while someone else is editing them (the server
  // would refuse with 423).
  const editor = useOtherEditor(doc.editing);
  const writable = doc.can_write;
  const hasMenu = useTabs().enabled || writable;
  const drag = useDocumentDrag(doc, writable && !editor);
  // While split view is open the note goes into the selected pane.
  const link = useSplitDocLink(doc, slug);
  // The URL's path is the left pane's note; with the right pane selected
  // (read view or its editor) that pane's note is the highlighted one.
  const rightId = useRouterState({
    select: (s) => {
      const q = s.location.search as DocumentSearch;
      return q.split !== undefined && q.pane === "right" ? q.split : undefined;
    },
  });
  const current = rightId === undefined ? undefined : rightId === doc.id;
  return (
    <li className="group/doc relative">
      <Link
        {...link}
        {...drag}
        data-doc-id={doc.id}
        aria-current={current ? "page" : undefined}
        className={cn(
          "flex h-(--sidebar-row) items-center gap-2 rounded-md px-2 text-muted-foreground text-sm outline-none hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring data-[dragging=true]:opacity-50",
          current === undefined
            ? "data-[status=active]:bg-sidebar-accent data-[status=active]:font-medium data-[status=active]:text-sidebar-accent-foreground"
            : current && "bg-sidebar-accent font-medium text-sidebar-accent-foreground",
          hasMenu && "pr-8",
        )}
      >
        <DocTypeIcon type={doc.type} />
        <span className="truncate">{doc.title || "Untitled"}</span>
        {editor && (
          <span className="ml-auto shrink-0" title={`${editor.username} is editing`}>
            <LockIcon className="size-3 text-amber-600" aria-hidden="true" />
            <span className="sr-only">{editor.username} is editing</span>
          </span>
        )}
      </Link>
      {hasMenu && (
        <div className="absolute inset-y-0 right-0.5 flex items-center opacity-0 transition-opacity group-hover/doc:opacity-100 group-focus-within/doc:opacity-100 group-has-data-[state=open]/doc:opacity-100 pointer-coarse:opacity-100">
          <DocumentRowMenu doc={doc} editor={editor} />
        </div>
      )}
    </li>
  );
}

/** "⋯" menu of a document row: Open in new tab (md+) and, with write access, Move to… */
function DocumentRowMenu({ doc, editor }: { doc: DocumentSummary; editor: UserRef | null }) {
  const [moving, setMoving] = useState(false);
  const tabs = useTabs();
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
          {tabs.enabled && (
            <DropdownMenuItem onSelect={() => tabs.open(doc.id, true)}>
              <FilePlusIcon /> Open in new tab
            </DropdownMenuItem>
          )}
          {doc.can_write && (
            <DropdownMenuItem onSelect={() => setMoving(true)} disabled={!!editor}>
              <FolderInputIcon /> {editor ? `Move to… (${editor.username} is editing)` : "Move to…"}
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <MoveDocumentDialog doc={doc} open={moving} onOpenChange={setMoving} />
    </>
  );
}
