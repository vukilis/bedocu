import { useCallback, useEffect, useState } from "react";
import { renameFolderPath } from "@/lib/folders";
import { loadJSON, STORAGE_PREFIX, saveJSON } from "@/lib/storage";

const EXPANDED_KEY = "sidebar-expanded";
const EXPAND_EVENT = "bedocu:expand-project";
const MOVE_TREE_EVENT = "bedocu:move-tree-keys";

/** A collection/folder key in one project's sidebar tree (see treeKey). */
export interface TreePlace {
  projectId: number;
  key: string;
}

/**
 * Splits keys into those that stay and those at or below `from`, which are
 * returned re-rooted at `to` (a moved folder keeps its expanded sub-folders).
 */
export function splitMovedKeys(
  keys: Iterable<string>,
  from: string,
  to: string,
): { kept: string[]; moved: string[] } {
  const kept: string[] = [];
  const moved: string[] = [];
  for (const k of keys) {
    if (k === from || k.startsWith(`${from}/`)) moved.push(to + k.slice(from.length));
    else kept.push(k);
  }
  return { kept, moved };
}

interface MoveTreeDetail {
  from: TreePlace;
  to: TreePlace;
  /** The moved keys, already re-rooted at to.key. */
  moved: string[];
}

/**
 * Keeps a moved folder's expanded state (and that of its sub-folders) where
 * it lands, also in another project: updates the stored lists, and the
 * mounted trees through an event.
 */
export function moveExpandedFolder(from: TreePlace, to: TreePlace): void {
  if (from.projectId === to.projectId && from.key === to.key) return;
  const fromKey = `sidebar-tree:${from.projectId}`;
  const { kept, moved } = splitMovedKeys(parseTreeKeys(loadJSON(fromKey)), from.key, to.key);
  if (moved.length === 0) return;
  if (from.projectId === to.projectId) {
    saveJSON(fromKey, [...new Set([...kept, ...moved])]);
  } else {
    saveJSON(fromKey, kept);
    const toKey = `sidebar-tree:${to.projectId}`;
    saveJSON(toKey, [...new Set([...parseTreeKeys(loadJSON(toKey)), ...moved])]);
  }
  window.dispatchEvent(
    new CustomEvent<MoveTreeDetail>(MOVE_TREE_EVENT, { detail: { from, to, moved } }),
  );
}

/**
 * Expands a project in the sidebar from elsewhere (the `project:<id>` start
 * view). Stored too, so a sidebar that mounts later starts with it open.
 */
export function requestExpandProject(id: number): void {
  const stored = parseExpanded(loadJSON(EXPANDED_KEY));
  if (!stored.has(id)) saveJSON(EXPANDED_KEY, [...stored, id]);
  window.dispatchEvent(new CustomEvent<number>(EXPAND_EVENT, { detail: id }));
}

/** Parses the stored expanded-project list, dropping anything that isn't a positive integer. */
export function parseExpanded(v: unknown): Set<number> {
  if (!Array.isArray(v)) return new Set();
  return new Set(v.filter((x): x is number => Number.isSafeInteger(x) && x > 0));
}

/** Which projects are expanded in the sidebar, persisted in localStorage. */
export function useExpandedProjects() {
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(() =>
    parseExpanded(loadJSON(EXPANDED_KEY)),
  );

  useEffect(() => saveJSON(EXPANDED_KEY, [...expanded]), [expanded]);

  const toggle = useCallback((id: number) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }, []);

  const expand = useCallback((id: number) => {
    setExpanded((prev) => (prev.has(id) ? prev : new Set(prev).add(id)));
  }, []);

  useEffect(() => {
    const onExpand = (e: Event) => {
      const id = (e as CustomEvent<unknown>).detail;
      if (typeof id === "number") expand(id);
    };
    window.addEventListener(EXPAND_EVENT, onExpand);
    return () => window.removeEventListener(EXPAND_EVENT, onExpand);
  }, [expand]);

  /** Forgets projects that no longer exist (deleted, or access revoked). */
  const prune = useCallback((existing: readonly number[]) => {
    setExpanded((prev) => {
      const keep = new Set(existing);
      const next = new Set([...prev].filter((id) => keep.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, []);

  return { expanded, toggle, expand, prune };
}

/** A stored collection/folder key: `c:<id>` or `c:<id>/<folder>` (see treeKey). */
const TREE_KEY = /^c:[1-9]\d*(?:\/[a-z0-9-]+)*$/;

/** Drops a localStorage entry of an older format (best effort). */
function forget(key: string) {
  try {
    localStorage.removeItem(STORAGE_PREFIX + key);
  } catch {
    // Storage unavailable: nothing to forget.
  }
}

/**
 * Parses a stored expanded-tree list, keeping only collection/folder keys.
 * Lists stored before collections existed held `dir` paths ("guide/api");
 * those don't match and are dropped, so the tree just starts collapsed.
 */
export function parseTreeKeys(v: unknown): Set<string> {
  if (!Array.isArray(v)) return new Set();
  return new Set(v.filter((x): x is string => typeof x === "string" && TREE_KEY.test(x)));
}

/**
 * Which collections and folders of one project are expanded, persisted in
 * localStorage per project (so lists of different projects never overwrite
 * each other). Keys come from treeKey.
 */
export function useExpandedTree(projectId: number) {
  const key = `sidebar-tree:${projectId}`;
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => {
    forget(`sidebar-folders:${projectId}`); // pre-collection format, see parseTreeKeys
    return parseTreeKeys(loadJSON(key));
  });

  useEffect(() => saveJSON(key, [...expanded]), [key, expanded]);

  const toggle = useCallback((k: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (!next.delete(k)) next.add(k);
      return next;
    });
  }, []);

  const expand = useCallback((k: string) => {
    setExpanded((prev) => (prev.has(k) ? prev : new Set(prev).add(k)));
  }, []);

  /** Expands every given key (e.g. the ancestors of the active document). */
  const expandAll = useCallback((keys: readonly string[]) => {
    setExpanded((prev) => {
      if (keys.every((k) => prev.has(k))) return prev;
      return new Set([...prev, ...keys]);
    });
  }, []);

  /** Forgets collections and folders that no longer exist. */
  const prune = useCallback((existing: readonly string[]) => {
    setExpanded((prev) => {
      const keep = new Set(existing);
      const next = new Set([...prev].filter((k) => keep.has(k)));
      return next.size === prev.size ? prev : next;
    });
  }, []);

  /** Follows a folder rename: key `from` and the keys below it move to `to`. */
  const rename = useCallback((from: string, to: string) => {
    setExpanded((prev) => {
      const next = new Set([...prev].map((k) => renameFolderPath(k, from, to)));
      return [...prev].every((k) => next.has(k)) ? prev : next;
    });
  }, []);

  useEffect(() => {
    const onMove = (e: Event) => {
      const { from, to, moved } = (e as CustomEvent<MoveTreeDetail>).detail;
      if (from.projectId !== projectId && to.projectId !== projectId) return;
      setExpanded((prev) => {
        const next = new Set(
          from.projectId === projectId ? splitMovedKeys(prev, from.key, to.key).kept : prev,
        );
        if (to.projectId === projectId) for (const k of moved) next.add(k);
        return next;
      });
    };
    window.addEventListener(MOVE_TREE_EVENT, onMove);
    return () => window.removeEventListener(MOVE_TREE_EVENT, onMove);
  }, [projectId]);

  return { expanded, toggle, expand, expandAll, prune, rename };
}
