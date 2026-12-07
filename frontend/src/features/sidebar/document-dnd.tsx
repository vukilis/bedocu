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
import { useMoveDocument } from "@/lib/api/documents";
import { apiErrorMessage } from "@/lib/api/errors";
import type { DocumentSummary } from "@/lib/api/types";

/** dataTransfer type of a dragged sidebar document (its id). */
const MIME = "application/x-bedocu-document";

/** A collapsed category/folder opens after the pointer rests on it this long. */
const EXPAND_DELAY_MS = 600;

/** Where a document can be dropped: a category's root or one of its folders. */
export interface DropTarget {
  categoryId: number;
  /** "" = category root. */
  folder: string;
  /** Shown in the toast, e.g. "Docs" or "Docs / api/v2". */
  label: string;
  /** The user can write the category (others never accept a drop). */
  writable: boolean;
}

interface DndContextValue {
  dragging: DocumentSummary | null;
  /** Key of the drop target under the pointer (see targetKey). */
  over: string | null;
  setOver: Dispatch<SetStateAction<string | null>>;
  start: (doc: DocumentSummary) => void;
  end: () => void;
  drop: (target: DropTarget) => void;
}

const DndContext = createContext<DndContextValue | null>(null);

function targetKey(t: Pick<DropTarget, "categoryId" | "folder">): string {
  return `${t.categoryId}:${t.folder}`;
}

/** Can doc be dropped on t? Not on its own place, and only into writable categories. */
export function canDrop(doc: Pick<DocumentSummary, "category_id" | "folder">, t: DropTarget) {
  return t.writable && !(t.categoryId === doc.category_id && t.folder === doc.folder);
}

/**
 * Drag and drop of sidebar documents onto categories and folders (native
 * HTML5 DnD, no library). The dragged note is kept in state, since drag
 * events other than drop can't read dataTransfer contents.
 */
export function DocumentDndProvider({ children }: { children: ReactNode }) {
  const [dragging, setDragging] = useState<DocumentSummary | null>(null);
  const [over, setOver] = useState<string | null>(null);
  const move = useMoveDocument();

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
        const doc = dragging;
        end();
        if (!doc || !canDrop(doc, target)) return;
        const title = doc.title || "Untitled";
        move.mutate(
          {
            id: doc.id,
            version: doc.version,
            category_id: target.categoryId,
            folder: target.folder,
          },
          {
            onSuccess: () => toast.success(`Moved “${title}” to ${target.label}`),
            onError: (err) => toast.error(apiErrorMessage(err, `Could not move “${title}”.`)),
          },
        );
      },
    }),
    [dragging, over, end, move.mutate],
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
    "data-dragging": dragging?.id === doc.id || undefined,
    onDragStart: (e: DragEvent<HTMLElement>) => {
      // The link's own URL data stays, so it can still be dropped into another tab.
      e.dataTransfer.setData(MIME, String(doc.id));
      e.dataTransfer.effectAllowed = "copyMove";
      start(doc);
    },
    onDragEnd: end,
  };
}

/**
 * Drop-target props for a category or folder <li> (it contains its child
 * rows, so the innermost folder under the pointer wins). onExpand opens a
 * collapsed target after the pointer rests on it.
 */
export function useDropTarget(target: DropTarget, open: boolean, onExpand: () => void) {
  const { dragging, over, setOver, drop } = useDnd();
  const key = targetKey(target);
  const isOver = dragging !== null && over === key;
  const accepts = dragging !== null && canDrop(dragging, target);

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
      if (!dragging || !e.dataTransfer.types.includes(MIME)) return;
      e.stopPropagation(); // an outer category/folder must not take it too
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
      if (!e.dataTransfer.types.includes(MIME)) return;
      e.preventDefault();
      e.stopPropagation();
      drop(target);
    },
  };
  return { props, isOver: isOver && accepts };
}
