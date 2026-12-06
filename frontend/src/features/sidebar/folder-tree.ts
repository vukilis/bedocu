import type { DocumentSummary } from "@/lib/api/types";

/** A folder inside a category, built from its documents' `folder` paths. */
export interface FolderNode {
  /** Last path segment, shown in the sidebar. */
  name: string;
  /** Full slug path inside the category, e.g. "api/v2". */
  path: string;
  folders: FolderNode[];
  docs: DocumentSummary[];
}

/**
 * Groups a category's documents into a folder tree. The root node has path "".
 * Folders are implicit (a folder exists while it holds a document), sorted by
 * name; documents keep the order of the input (the server sorts by title).
 */
export function buildFolderTree(docs: readonly DocumentSummary[]): FolderNode {
  const root: FolderNode = { name: "", path: "", folders: [], docs: [] };
  const byPath = new Map<string, FolderNode>([["", root]]);

  function folderNode(path: string): FolderNode {
    const existing = byPath.get(path);
    if (existing) return existing;
    const cut = path.lastIndexOf("/");
    const parent = folderNode(cut < 0 ? "" : path.slice(0, cut));
    const node: FolderNode = { name: path.slice(cut + 1), path, folders: [], docs: [] };
    parent.folders.push(node);
    byPath.set(path, node);
    return node;
  }

  for (const d of docs) folderNode(d.folder).docs.push(d);

  const sort = (n: FolderNode) => {
    n.folders.sort((a, b) => a.name.localeCompare(b.name));
    n.folders.forEach(sort);
  };
  sort(root);
  return root;
}

/** Every ancestor folder path of `folder`, itself included: "a/b" → ["a", "a/b"]. */
export function folderAncestors(folder: string): string[] {
  if (folder === "") return [];
  const parts = folder.split("/");
  return parts.map((_, i) => parts.slice(0, i + 1).join("/"));
}

/** All folder paths in a tree (root excluded). */
export function folderPaths(node: FolderNode): string[] {
  return node.folders.flatMap((f) => [f.path, ...folderPaths(f)]);
}
