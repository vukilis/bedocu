import { Link } from "@tanstack/react-router";
import {
  ChevronDownIcon,
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  FolderOpenIcon,
  LayersIcon,
  LibraryIcon,
} from "lucide-react";
import { createContext, Fragment, useCallback, useContext, useId, useMemo, useState } from "react";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { useCollections } from "@/lib/api/collections";
import { useProjectDocuments, useProjects } from "@/lib/api/projects";
import type { Collection, DocumentSummary, Project } from "@/lib/api/types";
import { locationLabel } from "@/lib/location-label";
import { cn } from "@/lib/utils";
import { documentLink } from "./links";

/** A place in a project: its root (collectionId null), a collection root (folder "") or a folder. */
interface Scope {
  collectionId: number | null;
  /** Slug path inside the collection ("" = its root). */
  folder: string;
}

/** Expanded nodes of one open popover; keys from nodeKey. */
interface TreeState {
  isOpen: (key: string) => boolean;
  toggle: (key: string) => void;
  close: () => void;
}

const TreeContext = createContext<TreeState | null>(null);

function useTree(): TreeState {
  const t = useContext(TreeContext);
  if (!t) throw new Error("useTree outside a location popover");
  return t;
}

const nodeKey = (projectId: number, s: Scope) => `${projectId}:${s.collectionId ?? ""}:${s.folder}`;

/** Every ancestor path of a folder, itself included: "a/b" → ["a", "a/b"]. */
function ancestors(folder: string): string[] {
  if (folder === "") return [];
  const parts = folder.split("/");
  return parts.map((_, i) => parts.slice(0, i + 1).join("/"));
}

const rowClass =
  "flex h-7 w-full min-w-0 items-center gap-1.5 rounded-sm px-1.5 text-left text-sm outline-none hover:bg-accent hover:text-accent-foreground focus-visible:bg-accent focus-visible:text-accent-foreground";

/** A folder inside a collection, built from its documents' `folder` paths. */
interface FolderNode {
  name: string;
  /** Path inside the collection, e.g. "api/v2"; "" = the collection root. */
  path: string;
  folders: FolderNode[];
  docs: DocumentSummary[];
}

/** Groups one collection's documents by folder; folders sorted by name, documents in input order. */
function folderTree(docs: readonly DocumentSummary[]): FolderNode {
  const root: FolderNode = { name: "", path: "", folders: [], docs: [] };
  const byPath = new Map<string, FolderNode>([["", root]]);
  const node = (path: string): FolderNode => {
    const found = byPath.get(path);
    if (found) return found;
    const cut = path.lastIndexOf("/");
    const n: FolderNode = { name: path.slice(cut + 1), path, folders: [], docs: [] };
    node(cut < 0 ? "" : path.slice(0, cut)).folders.push(n);
    byPath.set(path, n);
    return n;
  };
  for (const d of docs) node(d.folder).docs.push(d);
  const sort = (n: FolderNode) => {
    n.folders.sort((a, b) => a.name.localeCompare(b.name));
    n.folders.forEach(sort);
  };
  sort(root);
  return root;
}

/**
 * The note's location above its title: project → collection → folders.
 * Each segment opens a tree of that level, so the notes can be browsed with
 * the sidebar hidden. The project's tree also lists the other visible projects.
 */
export function DocumentBreadcrumb({
  doc,
}: {
  doc: Pick<DocumentSummary, "project_id" | "collection_id" | "folder" | "dir">;
}) {
  const projects = useProjects().data;
  const project = projects?.find((c) => c.id === doc.project_id);
  const collections = useCollections(doc.collection_id === null ? null : doc.project_id).data;
  const collection = collections?.find((c) => c.id === doc.collection_id);
  // Until the collections are loaded, the collection's slug (first segment of dir).
  const collectionLabel = collection?.name ?? doc.dir.split("/")[0] ?? "";
  const folders = doc.folder ? doc.folder.split("/") : [];
  const active: Scope = { collectionId: doc.collection_id, folder: doc.folder };

  return (
    <nav
      aria-label="Location"
      className="-ml-1 flex min-w-0 items-center gap-0.5 text-muted-foreground text-xs"
    >
      {!project ? (
        <span className="truncate px-1">…</span>
      ) : (
        <>
          <LocationMenu
            label={project.name}
            title={project.name}
            project={project}
            scope={{ collectionId: null, folder: "" }}
            active={active}
            others={projects?.filter((c) => c.id !== project.id) ?? []}
          />
          {doc.collection_id !== null && (
            <>
              <ChevronRightIcon className="size-3 shrink-0" aria-hidden="true" />
              <LocationMenu
                label={collectionLabel}
                title={locationLabel({
                  projectName: project.name,
                  collectionName: collectionLabel,
                })}
                project={project}
                scope={{ collectionId: doc.collection_id, folder: "" }}
                active={active}
              />
              {folders.map((name, i) => {
                const path = folders.slice(0, i + 1).join("/");
                return (
                  <Fragment key={path}>
                    <ChevronRightIcon className="size-3 shrink-0" aria-hidden="true" />
                    <LocationMenu
                      label={name}
                      title={locationLabel({
                        projectName: project.name,
                        collectionName: collectionLabel,
                        folder: path,
                      })}
                      project={project}
                      scope={{ collectionId: doc.collection_id, folder: path }}
                      active={active}
                    />
                  </Fragment>
                );
              })}
            </>
          )}
        </>
      )}
    </nav>
  );
}

function LocationMenu({
  label,
  title,
  project,
  scope,
  active,
  others,
}: {
  label: string;
  /** The full location, as a tooltip. */
  title: string;
  project: Project;
  /** The level whose contents the popover shows. */
  scope: Scope;
  /** Location of the open note, whose ancestors start expanded. */
  active: Scope;
  others?: readonly Project[];
}) {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className="group/loc flex min-w-0 items-center gap-0.5 rounded-sm px-1 py-0.5 outline-none hover:bg-accent hover:text-accent-foreground focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-accent data-[state=open]:text-accent-foreground"
        title={title}
      >
        <span className="truncate">{label}</span>
        <ChevronDownIcon
          className="size-3 shrink-0 opacity-50 group-hover/loc:opacity-100 group-data-[state=open]/loc:opacity-100"
          aria-hidden="true"
        />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="max-h-[min(28rem,var(--radix-popover-content-available-height))] w-72 overflow-y-auto p-1"
        // Start on the open note when it is in this tree.
        onOpenAutoFocus={(e) => {
          const el = e.currentTarget;
          if (!(el instanceof HTMLElement)) return;
          const current = el.querySelector<HTMLElement>("[data-status=active]");
          if (current) {
            e.preventDefault();
            current.focus();
            current.scrollIntoView({ block: "nearest" });
          }
        }}
      >
        <LocationTree
          project={project}
          scope={scope}
          active={active}
          others={others}
          close={() => setOpen(false)}
        />
      </PopoverContent>
    </Popover>
  );
}

function LocationTree({
  project,
  scope,
  active,
  others,
  close,
}: {
  project: Project;
  scope: Scope;
  active: Scope;
  others?: readonly Project[];
  close: () => void;
}) {
  // Mounted only while the popover is open; starts with the note's collection and folders open.
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => {
    if (active.collectionId === null) return new Set();
    const keys = ["", ...ancestors(active.folder)].map((folder) =>
      nodeKey(project.id, { collectionId: active.collectionId, folder }),
    );
    return new Set(keys);
  });
  const toggle = useCallback((key: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  }, []);
  const state = useMemo<TreeState>(
    () => ({ isOpen: (k) => expanded.has(k), toggle, close }),
    [expanded, toggle, close],
  );

  return (
    <TreeContext.Provider value={state}>
      <ul className="flex flex-col gap-0.5">
        <ScopeContents project={project} scope={scope} />
      </ul>
      {others && others.length > 0 && (
        <>
          <div className="-mx-1 my-1 h-px bg-border" />
          <p className="px-1.5 py-1 font-medium text-muted-foreground text-xs">Other projects</p>
          <ul className="flex flex-col gap-0.5">
            {others.map((c) => (
              <ProjectNode key={c.id} project={c} />
            ))}
          </ul>
        </>
      )}
    </TreeContext.Provider>
  );
}

/** A collapsed project in the "Other projects" list; its contents load on expand. */
function ProjectNode({ project }: { project: Project }) {
  const tree = useTree();
  const listId = useId();
  const key = `project:${project.id}`;
  const open = tree.isOpen(key);
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={listId}
        onClick={() => tree.toggle(key)}
        className={rowClass}
      >
        <Chevron open={open} />
        <LibraryIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="truncate">{project.name}</span>
        <span
          className="ml-auto pl-2 text-muted-foreground text-xs tabular-nums"
          aria-hidden="true"
        >
          {project.document_count}
        </span>
        <span className="sr-only">
          , {project.document_count} {project.document_count === 1 ? "document" : "documents"}
        </span>
      </button>
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-0.5 border-l pl-2">
          <ScopeContents project={project} scope={{ collectionId: null, folder: "" }} />
        </ul>
      )}
    </li>
  );
}

function Chevron({ open, muted = true }: { open: boolean; muted?: boolean }) {
  return (
    <ChevronRightIcon
      aria-hidden="true"
      className={cn(
        "size-3.5 shrink-0 transition-transform motion-reduce:transition-none",
        muted && "text-muted-foreground",
        open && "rotate-90",
      )}
    />
  );
}

function StatusRow({ error, retry }: { error: boolean; retry: () => void }) {
  if (!error) {
    return (
      <li className="flex h-7 items-center gap-2 px-1.5" role="status" aria-label="Loading">
        <Skeleton className="size-3.5" />
        <Skeleton className="h-3.5 w-3/4" />
      </li>
    );
  }
  return (
    <li className="flex items-center gap-2 px-1.5 py-1 text-muted-foreground text-xs" role="alert">
      Could not load documents.
      <button
        type="button"
        className="underline underline-offset-2 hover:text-foreground"
        onClick={retry}
      >
        Retry
      </button>
    </li>
  );
}

const empty = <li className="px-1.5 py-1 text-muted-foreground text-xs">No documents</li>;

/** What a project, collection or folder holds, as <li> items. */
function ScopeContents({ project, scope }: { project: Project; scope: Scope }) {
  const docs = useProjectDocuments(project.id);
  const atRoot = scope.collectionId === null;
  const collections = useCollections(project.id, { enabled: atRoot });

  if (docs.isPending || (atRoot && collections.isPending)) {
    return <StatusRow error={false} retry={() => {}} />;
  }
  if (docs.isError || (atRoot && collections.isError)) {
    return (
      <StatusRow
        error
        retry={() => {
          if (docs.isError) void docs.refetch();
          if (collections.isError) void collections.refetch();
        }}
      />
    );
  }
  const { collectionId } = scope;
  if (collectionId === null) {
    return <ProjectRoot project={project} docs={docs.data} collections={collections.data ?? []} />;
  }
  return (
    <CollectionScope
      project={project}
      collectionId={collectionId}
      docs={docs.data.filter((d) => d.collection_id === collectionId)}
      folder={scope.folder}
    />
  );
}

/** A project's collections (empty ones included), then the notes at its root. */
function ProjectRoot({
  project,
  docs,
  collections,
}: {
  project: Project;
  docs: readonly DocumentSummary[];
  collections: readonly Collection[];
}) {
  const byCollection = useMemo(() => {
    const m = new Map<number | null, DocumentSummary[]>();
    for (const d of docs) {
      const list = m.get(d.collection_id);
      if (list) list.push(d);
      else m.set(d.collection_id, [d]);
    }
    return m;
  }, [docs]);
  const rootDocs = byCollection.get(null) ?? [];
  if (collections.length === 0 && rootDocs.length === 0) return empty;
  return (
    <>
      {collections.map((c) => (
        <CollectionItem
          key={c.id}
          project={project}
          collection={c}
          docs={byCollection.get(c.id) ?? []}
        />
      ))}
      <DocItems project={project} docs={rootDocs} />
    </>
  );
}

function CollectionItem({
  project,
  collection,
  docs,
}: {
  project: Project;
  collection: Collection;
  docs: readonly DocumentSummary[];
}) {
  const tree = useTree();
  const listId = useId();
  const key = nodeKey(project.id, { collectionId: collection.id, folder: "" });
  const open = tree.isOpen(key);
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={listId}
        onClick={() => tree.toggle(key)}
        title={locationLabel({ projectName: project.name, collectionName: collection.name })}
        className={rowClass}
      >
        <Chevron open={open} />
        <LayersIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span className="truncate">{collection.name}</span>
      </button>
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-0.5 border-l pl-2">
          <CollectionScope project={project} collectionId={collection.id} docs={docs} folder="" />
        </ul>
      )}
    </li>
  );
}

/** The folder at `folder` of one collection, given that collection's documents. */
function CollectionScope({
  project,
  collectionId,
  docs,
  folder,
}: {
  project: Project;
  collectionId: number;
  docs: readonly DocumentSummary[];
  folder: string;
}) {
  const node = useMemo(() => {
    let n: FolderNode | undefined = folderTree(docs);
    for (const p of ancestors(folder)) n = n?.folders.find((f) => f.path === p);
    return n ?? null;
  }, [docs, folder]);
  if (!node || (node.folders.length === 0 && node.docs.length === 0)) return empty;
  return <FolderContents node={node} project={project} collectionId={collectionId} />;
}

function FolderContents({
  node,
  project,
  collectionId,
}: {
  node: FolderNode;
  project: Project;
  collectionId: number;
}) {
  return (
    <>
      {node.folders.map((f) => (
        <FolderItem key={f.path} node={f} project={project} collectionId={collectionId} />
      ))}
      <DocItems project={project} docs={node.docs} />
    </>
  );
}

function DocItems({ project, docs }: { project: Project; docs: readonly DocumentSummary[] }) {
  const tree = useTree();
  return docs.map((d) => (
    <li key={d.id}>
      <Link
        {...documentLink(d, project.slug)}
        onClick={tree.close}
        className={cn(
          rowClass,
          "text-muted-foreground data-[status=active]:bg-accent data-[status=active]:font-medium data-[status=active]:text-accent-foreground",
        )}
      >
        <FileTextIcon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="truncate">{d.title || "Untitled"}</span>
      </Link>
    </li>
  ));
}

function FolderItem({
  node,
  project,
  collectionId,
}: {
  node: FolderNode;
  project: Project;
  collectionId: number;
}) {
  const tree = useTree();
  const listId = useId();
  const key = nodeKey(project.id, { collectionId, folder: node.path });
  const open = tree.isOpen(key);
  const Icon = open ? FolderOpenIcon : FolderIcon;
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={listId}
        onClick={() => tree.toggle(key)}
        title={node.path}
        className={cn(rowClass, "text-muted-foreground")}
      >
        <Chevron open={open} muted={false} />
        <Icon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="truncate">{node.name}</span>
      </button>
      {open && (
        <ul id={listId} className="mt-0.5 ml-3 flex flex-col gap-0.5 border-l pl-2">
          <FolderContents node={node} project={project} collectionId={collectionId} />
        </ul>
      )}
    </li>
  );
}
