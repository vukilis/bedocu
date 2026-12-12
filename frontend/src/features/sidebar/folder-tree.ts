import type { Collection, DocType, DocumentSummary, UserRef } from "@/lib/api/types";

/**
 * The sidebar tree of one project (v2 hierarchy Project → Collection →
 * Folder → Document): the notes at the project root, then the collections,
 * each holding implicit folders (a folder exists while it holds a note).
 */
export interface ProjectTreeData {
  /** Notes at the project root, in input order (the server sorts by title). */
  docs: DocumentSummary[];
  /** Ordered by position, then name. */
  collections: CollectionNode[];
}

/** A collection or a folder inside one. */
export interface TreeNode {
  /** Shown in the sidebar: the collection's name, or the folder's last segment. */
  name: string;
  /** Expanded-state key, see treeKey. */
  key: string;
  collectionId: number;
  /** Folder path inside the collection: "" for the collection itself, e.g. "api/v2". */
  folder: string;
  folders: TreeNode[];
  docs: DocumentSummary[];
}

export interface CollectionNode extends TreeNode {
  /**
   * The collection row, or null when a note points at a collection the list
   * doesn't hold (not loaded, or just created elsewhere): the node is then
   * named by the slug in the note's `dir`.
   */
  collection: Collection | null;
}

/**
 * Expanded-state key of a collection (`c:<id>`) or a folder in one
 * (`c:<id>/<folder>`). Keys are id-based, so renaming a collection keeps
 * its state; collections and folders never collide.
 */
export function treeKey(collectionId: number, folder = ""): string {
  return folder === "" ? `c:${collectionId}` : `c:${collectionId}/${folder}`;
}

/** Sort order of collections: position, then name. */
export function compareCollections(
  a: Pick<Collection, "position" | "name">,
  b: Pick<Collection, "position" | "name">,
) {
  return a.position - b.position || a.name.localeCompare(b.name);
}

/**
 * Builds a project's tree from its notes and its collections. Every listed
 * collection shows, empty or not. Folders are sorted by name; notes keep
 * the input order.
 */
export function buildProjectTree(
  docs: readonly DocumentSummary[],
  collections: readonly Collection[] = [],
): ProjectTreeData {
  const tree: ProjectTreeData = { docs: [], collections: [] };
  const byKey = new Map<string, TreeNode>();

  const newNode = (collectionId: number, folder: string, name: string): TreeNode => ({
    name,
    key: treeKey(collectionId, folder),
    collectionId,
    folder,
    folders: [],
    docs: [],
  });

  const addCollection = (collection: Collection | null, id: number, name: string) => {
    const n: CollectionNode = { ...newNode(id, "", name), collection };
    tree.collections.push(n);
    byKey.set(n.key, n);
    return n;
  };

  for (const c of [...collections].sort(compareCollections)) {
    if (!byKey.has(treeKey(c.id))) addCollection(c, c.id, c.name);
  }
  const listed = tree.collections.length;

  function node(collectionId: number, folder: string, dir: string): TreeNode {
    const existing = byKey.get(treeKey(collectionId, folder));
    if (existing) return existing;
    if (folder === "") {
      // dir = <collection-slug>[/<folder>]: the slug stands in for the name.
      const slash = dir.indexOf("/");
      return addCollection(null, collectionId, slash < 0 ? dir : dir.slice(0, slash));
    }
    const cut = folder.lastIndexOf("/");
    const parent = node(collectionId, cut < 0 ? "" : folder.slice(0, cut), dir);
    const n = newNode(collectionId, folder, folder.slice(cut + 1));
    parent.folders.push(n);
    byKey.set(n.key, n);
    return n;
  }

  for (const d of docs) {
    if (d.collection_id === null) tree.docs.push(d);
    else node(d.collection_id, d.folder, d.dir).docs.push(d);
  }

  // Unlisted collections go after the listed ones, by name.
  const unlisted = tree.collections.splice(listed);
  unlisted.sort((a, b) => a.name.localeCompare(b.name));
  tree.collections.push(...unlisted);

  const sort = (n: TreeNode) => {
    n.folders.sort((a, b) => a.name.localeCompare(b.name));
    n.folders.forEach(sort);
  };
  tree.collections.forEach(sort);
  return tree;
}

/**
 * The keys to expand so a note at (collectionId, folder) is visible: its
 * collection and every folder above it, itself included.
 * (5, "a/b") → ["c:5", "c:5/a", "c:5/a/b"].
 */
export function treeAncestors(collectionId: number | null, folder: string): string[] {
  if (collectionId === null) return [];
  const keys = [treeKey(collectionId)];
  if (folder === "") return keys;
  const parts = folder.split("/");
  return [...keys, ...parts.map((_, i) => treeKey(collectionId, parts.slice(0, i + 1).join("/")))];
}

/** Users editing a note in node or anywhere below it (one entry per note). */
export function nodeEditors(node: TreeNode): UserRef[] {
  const out: UserRef[] = [];
  const walk = (n: TreeNode) => {
    for (const d of n.docs) if (d.editing) out.push(d.editing);
    n.folders.forEach(walk);
  };
  walk(node);
  return out;
}

/**
 * The tree with only the notes of one type (null = unfiltered, the tree
 * itself). Folders left without a matching note anywhere below them are
 * dropped; collections always stay.
 */
export function filterTreeByType(tree: ProjectTreeData, type: DocType | null): ProjectTreeData {
  if (type === null) return tree;
  const keep = (d: DocumentSummary) => (d.type ?? "documentation") === type;
  const folder = (n: TreeNode): TreeNode | null => {
    const folders = n.folders.map(folder).filter((f): f is TreeNode => f !== null);
    const docs = n.docs.filter(keep);
    return folders.length === 0 && docs.length === 0 ? null : { ...n, folders, docs };
  };
  return {
    docs: tree.docs.filter(keep),
    collections: tree.collections.map((c) => ({
      ...c,
      folders: c.folders.map(folder).filter((f): f is TreeNode => f !== null),
      docs: c.docs.filter(keep),
    })),
  };
}

/** Every collection and folder key of a tree. */
export function treeKeys(tree: ProjectTreeData): string[] {
  const walk = (n: TreeNode): string[] => [n.key, ...n.folders.flatMap(walk)];
  return tree.collections.flatMap(walk);
}

// --- Path-based tree (the document breadcrumb's folder picker) ---

/**
 * A directory inside a project, built from its documents' `dir` paths
 * ([<collection-slug>/][<folder>]). A top-level node is a collection (named
 * by its slug), deeper nodes are folders inside it. The sidebar uses
 * buildProjectTree instead, which knows empty collections and their names.
 */
export interface FolderNode {
  /** Last path segment. */
  name: string;
  /** Full slug path inside the project (the documents' `dir`), e.g. "guide/api/v2". */
  path: string;
  /** The collection the node is in (or is); null only for the root. */
  collectionId: number | null;
  /** Folder path inside the collection: "" for the collection node itself, e.g. "api/v2". */
  folder: string;
  folders: FolderNode[];
  docs: DocumentSummary[];
}

/**
 * Groups a project's documents into a tree by `dir`. The root node has
 * path "". Directories are implicit (a node exists while it holds a
 * document), sorted by name; documents keep the order of the input.
 */
export function buildFolderTree(docs: readonly DocumentSummary[]): FolderNode {
  const root: FolderNode = {
    name: "",
    path: "",
    collectionId: null,
    folder: "",
    folders: [],
    docs: [],
  };
  const byPath = new Map<string, FolderNode>([["", root]]);

  function node(path: string, collectionId: number | null): FolderNode {
    const existing = byPath.get(path);
    if (existing) return existing;
    const cut = path.lastIndexOf("/");
    const parent = node(cut < 0 ? "" : path.slice(0, cut), collectionId);
    const slash = path.indexOf("/");
    const n: FolderNode = {
      name: path.slice(cut + 1),
      path,
      collectionId,
      folder: slash < 0 ? "" : path.slice(slash + 1),
      folders: [],
      docs: [],
    };
    parent.folders.push(n);
    byPath.set(path, n);
    return n;
  }

  for (const d of docs) node(d.dir, d.collection_id).docs.push(d);

  const sort = (n: FolderNode) => {
    n.folders.sort((a, b) => a.name.localeCompare(b.name));
    n.folders.forEach(sort);
  };
  sort(root);
  return root;
}

/** Every ancestor path of `path`, itself included: "a/b" → ["a", "a/b"]. */
export function folderAncestors(path: string): string[] {
  if (path === "") return [];
  const parts = path.split("/");
  return parts.map((_, i) => parts.slice(0, i + 1).join("/"));
}

/** All node paths in a tree (root excluded). */
export function folderPaths(node: FolderNode): string[] {
  return node.folders.flatMap((f) => [f.path, ...folderPaths(f)]);
}
