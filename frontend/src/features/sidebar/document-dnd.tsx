import {
  createContext,
  type Dispatch,
  type DragEvent,
  type ReactNode,
  type SetStateAction,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { toast } from "sonner";
import { useMoveCollection, useMoveFolder } from "@/lib/api/collections";
import { useMoveDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import { lockHolder } from "@/lib/api/locks";
import type { Collection, DocumentSummary } from "@/lib/api/types";
import { moveExpandedFolder } from "./expanded";
import { type FolderPlace, folderMoveProblem, lastSegment } from "./folder-move";
import { treeKey } from "./folder-tree";

/** dataTransfer type of a dragged sidebar document (its id). */
const MIME = "application/x-bedocu-document";
/** dataTransfer type of a dragged sidebar collection (its id). */
const COLLECTION_MIME = "application/x-bedocu-collection";
/** dataTransfer type of a dragged sidebar folder (its collection id and path). */
const FOLDER_MIME = "application/x-bedocu-folder";

/** A collapsed project/folder opens after the pointer rests on it this long. */
const EXPAND_DELAY_MS = 600;

/** Where a document can be dropped: a project's root, a collection or a folder in one. */
export interface DropTarget {
  projectId: number;
  /** null = the project root. */
  collectionId: number | null;
  /** Inside the collection; "" = its root (always "" without a collection). */
  folder: string;
  /** Shown in the toast, e.g. "Docs" or "Docs / api/v2". */
  label: string;
  /** The user can write the project (others never accept a drop). */
  writable: boolean;
}

/** A dragged folder: where it is (FolderPlace) and its project. */
export interface DraggedFolder extends FolderPlace {
  projectId: number;
}

/** What is being dragged: a note, a collection or a folder (with all their notes). */
export type Dragged =
  | { kind: "document"; doc: DocumentSummary }
  | { kind: "collection"; collection: Collection }
  | { kind: "folder"; folder: DraggedFolder };

interface DndContextValue {
  dragging: Dragged | null;
  /** Key of the drop target under the pointer (see targetKey). */
  over: string | null;
  setOver: Dispatch<SetStateAction<string | null>>;
  start: (item: Dragged) => void;
  end: () => void;
  drop: (target: DropTarget) => void;
}

const DndContext = createContext<DndContextValue | null>(null);

function targetKey(t: Pick<DropTarget, "projectId" | "collectionId" | "folder">): string {
  return `${t.projectId}:${t.collectionId ?? ""}:${t.folder}`;
}

/**
 * Does a target take part in dragging item at all? Notes go to any target;
 * collections only to a project (its root), so over a collection or folder
 * row the event bubbles to the project around it; folders only to a
 * collection or a folder (they live inside collections).
 */
export function handlesDrag(item: Dragged, t: DropTarget) {
  if (item.kind === "document") return true;
  if (item.kind === "collection") return t.collectionId === null;
  return t.collectionId !== null;
}

/** Can item be dropped on t? */
export function canDropItem(item: Dragged, t: DropTarget) {
  if (item.kind === "document") return canDrop(item.doc, t);
  if (item.kind === "collection") return canDropCollection(item.collection, t);
  return canDropFolder(item.folder, t);
}

/**
 * Can a folder be dropped on t (a collection or folder, becoming its
 * sub-folder)? Not into itself or below, not onto its own parent.
 */
export function canDropFolder(f: FolderPlace, t: DropTarget) {
  return (
    t.writable &&
    t.collectionId !== null &&
    folderMoveProblem(f, { collectionId: t.collectionId, folder: t.folder }) === null
  );
}

/** Can a collection be dropped on t? Only onto another writable project. */
export function canDropCollection(c: Pick<Collection, "project_id">, t: DropTarget) {
  return t.writable && t.collectionId === null && t.projectId !== c.project_id;
}

/** A toast text for a failed move; a note being edited names its editor. */
export function moveErrorMessage(err: unknown, fallback: string) {
  const lock = lockHolder(err);
  if (lock) return `${lock.user.username} is editing a note in it. Try again later.`;
  return apiErrorMessage(err, fallback);
}

/** Can doc be dropped on t? Not on its own place, and only into writable projects. */
export function canDrop(
  doc: Pick<DocumentSummary, "project_id" | "collection_id" | "folder">,
  t: DropTarget,
) {
  return (
    t.writable &&
    !(
      t.projectId === doc.project_id &&
      t.collectionId === doc.collection_id &&
      t.folder === doc.folder
    )
  );
}

/**
 * Drag and drop in the sidebar (native HTML5 DnD, no library): notes onto
 * projects, collections and folders; collections onto other projects;
 * folders onto collections and other folders (any writable project). The
 * dragged item is kept in state, since drag events other than drop can't
 * read dataTransfer contents.
 */
export function DocumentDndProvider({ children }: { children: ReactNode }) {
  const [dragging, setDragging] = useState<Dragged | null>(null);
  const [over, setOver] = useState<string | null>(null);
  const move = useMoveDocument();
  const moveCollection = useMoveCollection();
  const moveFolder = useMoveFolder();

  const end = useCallback(() => {
    setDragging(null);
    setOver(null);
  }, []);

  const value = useMemo<DndContextValue>(
    () => ({
      dragging,
      over,
      setOver,
      start: setDragging,
      end,
      drop: (target) => {
        const item = dragging;
        end();
        if (!item || !canDropItem(item, target)) return;
        if (item.kind === "collection") {
          const c = item.collection;
          moveCollection.mutate(
            { id: c.id, projectId: target.projectId, fromProjectId: c.project_id },
            {
              onSuccess: () => toast.success(`Moved collection “${c.name}” to ${target.label}`),
              onError: (err) => toast.error(moveErrorMessage(err, `Could not move “${c.name}”.`)),
            },
          );
          return;
        }
        if (item.kind === "folder") {
          const f = item.folder;
          const name = lastSegment(f.folder);
          if (target.collectionId === null) return;
          moveFolder.mutate(
            {
              collectionId: f.collectionId,
              projectId: f.projectId,
              folder: f.folder,
              toCollectionId: target.collectionId,
              toProjectId: target.projectId,
              parent: target.folder,
            },
            {
              onSuccess: (res) => {
                // Keep it (and its sub-folders) expanded where it landed.
                moveExpandedFolder(
                  { projectId: f.projectId, key: treeKey(f.collectionId, f.folder) },
                  { projectId: res.project_id, key: treeKey(res.collection_id, res.folder) },
                );
                toast.success(`Moved folder “${name}” to ${target.label}`);
              },
              onError: (err) => toast.error(moveErrorMessage(err, `Could not move “${name}”.`)),
            },
          );
          return;
        }
        const doc = item.doc;
        const title = doc.title || "Untitled";
        move.mutate(
          {
            id: doc.id,
            version: doc.version,
            project_id: target.projectId,
            collection_id: target.collectionId,
            folder: target.folder,
          },
          {
            onSuccess: () => toast.success(`Moved “${title}” to ${target.label}`),
            onError: (err) => toast.error(moveErrorMessage(err, `Could not move “${title}”.`)),
          },
        );
      },
    }),
    [dragging, over, end, move.mutate, moveCollection.mutate, moveFolder.mutate],
  );

  return <DndContext value={value}>{children}</DndContext>;
}

function useDnd(): DndContextValue {
  const ctx = useContext(DndContext);
  if (!ctx) throw new Error("useDnd outside DocumentDndProvider");
  return ctx;
}

/** Drag-source props for a document row; undefined if the user can't move it. */
export function useDocumentDrag(doc: DocumentSummary, writable: boolean) {
  const { dragging, start, end } = useDnd();
  if (!writable) return undefined;
  return {
    draggable: true,
    "data-dragging": (dragging?.kind === "document" && dragging.doc.id === doc.id) || undefined,
    onDragStart: (e: DragEvent<HTMLElement>) => {
      // The link's own URL data stays, so it can still be dropped into another tab.
      e.dataTransfer.setData(MIME, String(doc.id));
      e.dataTransfer.effectAllowed = "copyMove";
      start({ kind: "document", doc });
    },
    onDragEnd: end,
  };
}

/** Drag-source props for a collection row; undefined if the user can't move it. */
export function useCollectionDrag(collection: Collection | null, writable: boolean) {
  const { dragging, start, end } = useDnd();
  if (!writable || !collection) return undefined;
  return {
    draggable: true,
    "data-dragging":
      (dragging?.kind === "collection" && dragging.collection.id === collection.id) || undefined,
    onDragStart: (e: DragEvent<HTMLElement>) => {
      e.stopPropagation();
      e.dataTransfer.setData(COLLECTION_MIME, String(collection.id));
      e.dataTransfer.effectAllowed = "move";
      start({ kind: "collection", collection });
    },
    onDragEnd: end,
  };
}

/** Drag-source props for a folder row; undefined if the user can't move it. */
export function useFolderDrag(folder: DraggedFolder, writable: boolean) {
  const { dragging, start, end } = useDnd();
  if (!writable) return undefined;
  return {
    draggable: true,
    "data-dragging":
      (dragging?.kind === "folder" &&
        dragging.folder.collectionId === folder.collectionId &&
        dragging.folder.folder === folder.folder) ||
      undefined,
    onDragStart: (e: DragEvent<HTMLElement>) => {
      e.stopPropagation();
      e.dataTransfer.setData(FOLDER_MIME, `${folder.collectionId}:${folder.folder}`);
      e.dataTransfer.effectAllowed = "move";
      start({ kind: "folder", folder });
    },
    onDragEnd: end,
  };
}

/** Is this a sidebar drag (not a file or a link from elsewhere)? */
function isOurs(e: DragEvent<HTMLElement>) {
  const types = e.dataTransfer.types;
  return types.includes(MIME) || types.includes(COLLECTION_MIME) || types.includes(FOLDER_MIME);
}

/**
 * Drop-target props for a project, collection or folder <li> (it contains its child
 * rows, so the innermost folder under the pointer wins). onExpand opens a
 * collapsed target after the pointer rests on it.
 */
export function useDropTarget(target: DropTarget, open: boolean, onExpand: () => void) {
  const { dragging, over, setOver, drop } = useDnd();
  const key = targetKey(target);
  const isOver = dragging !== null && over === key;
  const handles = dragging !== null && handlesDrag(dragging, target);
  const accepts = handles && dragging !== null && canDropItem(dragging, target);

  // The latest onExpand, so a new callback identity doesn't restart the timer.
  const expandRef = useRef(onExpand);
  expandRef.current = onExpand;
  useEffect(() => {
    if (!isOver || open) return;
    const t = window.setTimeout(() => expandRef.current(), EXPAND_DELAY_MS);
    return () => window.clearTimeout(t);
  }, [isOver, open]);

  const props = {
    onDragOver: (e: DragEvent<HTMLElement>) => {
      if (!dragging || !handles || !isOurs(e)) return;
      e.stopPropagation(); // an outer project/folder must not take it too
      setOver(key);
      if (!accepts) {
        e.dataTransfer.dropEffect = "none";
        return;
      }
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
    },
    onDragLeave: (e: DragEvent<HTMLElement>) => {
      const to = e.relatedTarget;
      if (to instanceof Node && e.currentTarget.contains(to)) return;
      setOver((cur) => (cur === key ? null : cur));
    },
    onDrop: (e: DragEvent<HTMLElement>) => {
      if (!handles || !isOurs(e)) return;
      e.preventDefault();
      e.stopPropagation();
      drop(target);
    },
  };
  return { props, isOver: isOver && accepts };
}
