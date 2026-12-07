/**
 * The path `path` gets when folder `from` is renamed to `to`: `from` itself
 * and every folder below it move, anything else is returned unchanged.
 * renameFolderPath("api/v2/x", "api/v2", "api/v3") → "api/v3/x".
 */
export function renameFolderPath(path: string, from: string, to: string): string {
  if (from === "" || from === to) return path;
  if (path === from) return to;
  return path.startsWith(`${from}/`) ? to + path.slice(from.length) : path;
}

/** The parent of a folder path: "a/b" → "a", "a" → "". */
export function parentFolder(path: string): string {
  const cut = path.lastIndexOf("/");
  return cut < 0 ? "" : path.slice(0, cut);
}
