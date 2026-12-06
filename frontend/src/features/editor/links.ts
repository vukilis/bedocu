// Attachment link helpers (kept apart from markdown.ts so the editor route
// can use them without pulling markdown-it into its chunk).

/** Where a document lives, to resolve relative attachment links. */
export interface RenderEnv {
  categoryId: number | null;
  /** Slug path inside the category ("" = root). */
  folder: string;
}

/**
 * Number of "../" a document in `folder` needs to reach its category root
 * (AGENTS.md: attachments are linked relative to the document file).
 */
export function folderDepth(folder: string): number {
  return folder.split("/").filter((s) => s.trim() !== "").length;
}

/** The relative Markdown link from a document in `folder` to a category path like "_attachments/x.png". */
export function relativeFromFolder(folder: string, categoryPath: string): string {
  return "../".repeat(folderDepth(folder)) + categoryPath;
}

const ATTACHMENTS_PREFIX = "/c/_attachments/";

/**
 * Maps a relative link that points into the category's _attachments/ to the
 * API URL that serves it; anything else is returned unchanged.
 */
export function resolveAttachmentUrl(href: string, env: RenderEnv | undefined): string {
  if (!env || env.categoryId === null || href === "" || /^[a-z][a-z0-9+.-]*:|^[/#?]/i.test(href)) {
    return href;
  }
  let url: URL;
  try {
    const base = `http://x/c/${env.folder ? `${env.folder.replace(/\/+$/, "")}/` : ""}`;
    url = new URL(href, base);
  } catch {
    return href;
  }
  if (!url.pathname.startsWith(ATTACHMENTS_PREFIX)) return href;
  const name = url.pathname.slice(ATTACHMENTS_PREFIX.length);
  if (name === "" || name.includes("/")) return href;
  return `/api/v1/categories/${env.categoryId}/attachments/${name}`;
}

/** The Markdown to insert for an uploaded file: an image embed or a plain link. */
export function uploadMarkdown(name: string, mimeType: string, link: string): string {
  const label = name.replace(/\.[^.]*$/, "").replace(/[[\]\\\n]/g, "") || "file";
  return mimeType.startsWith("image/") ? `![${label}](${link})` : `[${label}](${link})`;
}
