import { Link } from "@tanstack/react-router";
import {
  ChevronDownIcon,
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  FolderOpenIcon,
  LibraryIcon,
} from "lucide-react";
import { createContext, Fragment, useCallback, useContext, useId, useMemo, useState } from "react";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { buildFolderTree, type FolderNode, folderAncestors } from "@/features/sidebar/folder-tree";
import { useProjectDocuments, useProjects } from "@/lib/api/projects";
import type { Project } from "@/lib/api/types";
import { cn } from "@/lib/utils";
import { documentLink } from "./links";

/** Expanded nodes of one open popover; keys are `<projectId>:<folder path>`. */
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

const nodeKey = (projectId: number, path: string) => `${projectId}:${path}`;

const rowClass =
  "flex h-7 w-full min-w-0 items-center gap-1.5 rounded-sm px-1.5 text-left text-sm outline-none hover:bg-accent hover:text-accent-foreground focus-visible:bg-accent focus-visible:text-accent-foreground";

/**
 * The note's project and folder path above its title. Each segment opens a
 * tree of that project or folder, so the notes can be browsed with the
 * sidebar hidden. The project's tree also lists the other visible projects.
 */
export function DocumentBreadcrumb({ projectId, folder }: { projectId: number; folder: string }) {
  const projects = useProjects().data;
  const project = projects?.find((c) => c.id === projectId);
  const parts = folder ? folder.split("/") : [];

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
            project={project}
            path=""
            activeFolder={folder}
            others={projects?.filter((c) => c.id !== projectId) ?? []}
          />
          {parts.map((p, i) => {
            const path = parts.slice(0, i + 1).join("/");
            return (
              <Fragment key={path}>
                <ChevronRightIcon className="size-3 shrink-0" aria-hidden="true" />
                <LocationMenu label={p} project={project} path={path} activeFolder={folder} />
              </Fragment>
            );
          })}
        </>
      )}
    </nav>
  );
}

function LocationMenu({
  label,
  project,
  path,
  activeFolder,
  others,
}: {
  label: string;
  project: Project;
  /** Folder whose contents the popover shows; "" = the project root. */
  path: string;
  /** Folder of the open note, whose ancestors start expanded. */
  activeFolder: string;
  others?: readonly Project[];
}) {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className="group/loc flex min-w-0 items-center gap-0.5 rounded-sm px-1 py-0.5 outline-none hover:bg-accent hover:text-accent-foreground focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-accent data-[state=open]:text-accent-foreground"
        title={path ? `${project.name} / ${path}` : project.name}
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
          const active = el.querySelector<HTMLElement>("[data-status=active]");
          if (active) {
            e.preventDefault();
            active.focus();
            active.scrollIntoView({ block: "nearest" });
          }
        }}
      >
        <LocationTree
          project={project}
          path={path}
          activeFolder={activeFolder}
          others={others}
          close={() => setOpen(false)}
        />
      </PopoverContent>
    </Popover>
  );
}

function LocationTree({
  project,
  path,
  activeFolder,
  others,
  close,
}: {
  project: Project;
  path: string;
  activeFolder: string;
  others?: readonly Project[];
  close: () => void;
}) {
  // Mounted only while the popover is open; starts with the note's folders open.
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(
    () => new Set(folderAncestors(activeFolder).map((p) => nodeKey(project.id, p))),
  );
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
        <ProjectContents project={project} path={path} />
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

/** A collapsed project in the "Other projects" list; its documents load on expand. */
function ProjectNode({ project }: { project: Project }) {
  const tree = useTree();
  const listId = useId();
  const key = nodeKey(project.id, "");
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
        <ChevronRightIcon
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
            open && "rotate-90",
          )}
        />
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
          <ProjectContents project={project} path="" />
        </ul>
      )}
    </li>
  );
}

/** The folder at `path` in a project: its sub-folders and documents, as <li> items. */
function ProjectContents({ project, path }: { project: Project; path: string }) {
  const docs = useProjectDocuments(project.id);
  const node = useMemo(() => {
    if (!docs.data) return null;
    let n: FolderNode | undefined = buildFolderTree(docs.data);
    for (const p of folderAncestors(path)) n = n?.folders.find((f) => f.path === p);
    return n ?? null;
  }, [docs.data, path]);

  if (docs.isPending) {
    return (
      <li className="flex h-7 items-center gap-2 px-1.5" role="status" aria-label="Loading">
        <Skeleton className="size-3.5" />
        <Skeleton className="h-3.5 w-3/4" />
      </li>
    );
  }
  if (docs.isError) {
    return (
      <li
        className="flex items-center gap-2 px-1.5 py-1 text-muted-foreground text-xs"
        role="alert"
      >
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
  }
  if (!node || (node.folders.length === 0 && node.docs.length === 0)) {
    return <li className="px-1.5 py-1 text-muted-foreground text-xs">No documents</li>;
  }
  return <FolderContents node={node} project={project} />;
}

function FolderContents({ node, project }: { node: FolderNode; project: Project }) {
  const tree = useTree();
  return (
    <>
      {node.folders.map((f) => (
        <FolderItem key={f.path} node={f} project={project} />
      ))}
      {node.docs.map((d) => (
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
      ))}
    </>
  );
}

function FolderItem({ node, project }: { node: FolderNode; project: Project }) {
  const tree = useTree();
  const listId = useId();
  const key = nodeKey(project.id, node.path);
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
          <FolderContents node={node} project={project} />
        </ul>
      )}
    </li>
  );
}
