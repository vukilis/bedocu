import { useCallback, useEffect, useState } from "react";
import { renameFolderPath } from "@/lib/folders";
import { loadJSON, saveJSON } from "@/lib/storage";

const EXPANDED_KEY = "sidebar-expanded";

/** Parses the stored expanded-category list, dropping anything that isn't a positive integer. */
export function parseExpanded(v: unknown): Set<number> {
  if (!Array.isArray(v)) return new Set();
  return new Set(v.filter((x): x is number => Number.isSafeInteger(x) && x > 0));
}

/** Which categories are expanded in the sidebar, persisted in localStorage. */
export function useExpandedCategories() {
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

  /** Forgets categories that no longer exist (deleted, or access revoked). */
  const prune = useCallback((existing: readonly number[]) => {
    setExpanded((prev) => {
      const keep = new Set(existing);
      const next = new Set([...prev].filter((id) => keep.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, []);

  return { expanded, toggle, expand, prune };
}

/** Parses a stored expanded-folder list, keeping only non-empty strings. */
export function parseFolderPaths(v: unknown): Set<string> {
  if (!Array.isArray(v)) return new Set();
  return new Set(v.filter((x): x is string => typeof x === "string" && x !== ""));
}

/**
 * Which folders of one category are expanded, persisted in localStorage per
 * category (so lists of different categories never overwrite each other).
 */
export function useExpandedFolders(categoryId: number) {
  const key = `sidebar-folders:${categoryId}`;
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() =>
    parseFolderPaths(loadJSON(key)),
  );

  useEffect(() => saveJSON(key, [...expanded]), [key, expanded]);

  const toggle = useCallback((path: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (!next.delete(path)) next.add(path);
      return next;
    });
  }, []);

  /** Expands every given folder (e.g. the ancestors of the active document). */
  const expandAll = useCallback((paths: readonly string[]) => {
    setExpanded((prev) => {
      if (paths.every((p) => prev.has(p))) return prev;
      return new Set([...prev, ...paths]);
    });
  }, []);

  /** Forgets folders that no longer exist. */
  const prune = useCallback((existing: readonly string[]) => {
    setExpanded((prev) => {
      const keep = new Set(existing);
      const next = new Set([...prev].filter((p) => keep.has(p)));
      return next.size === prev.size ? prev : next;
    });
  }, []);

  /** Follows a folder rename: `from` and the folders below it move to `to`. */
  const rename = useCallback((from: string, to: string) => {
    setExpanded((prev) => {
      const next = new Set([...prev].map((p) => renameFolderPath(p, from, to)));
      return [...prev].every((p) => next.has(p)) ? prev : next;
    });
  }, []);

  return { expanded, toggle, expandAll, prune, rename };
}
