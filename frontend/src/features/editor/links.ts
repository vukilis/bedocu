// Attachment link helpers (kept apart from markdown.ts so the editor route
// can use them without pulling markdown-it into its chunk).

/** Where a document lives, to resolve relative attachment links. */
export interface RenderEnv {
  categoryId: number | null;
  /** Slug path inside the category ("" = root). */
  folder: string;
  /**
   * URL prefix that serves attachments by stored name instead of the
   * category API (public share pages: /api/v1/public/shares/<token>/attachments/).
   */
  attachmentBase?: string;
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
  if (
    !env ||
    (env.categoryId === null && !env.attachmentBase) ||
    href === "" ||
    /^[a-z][a-z0-9+.-]*:|^[/#?]/i.test(href)
  ) {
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
  if (env.attachmentBase) return env.attachmentBase + name;
  return `/api/v1/categories/${env.categoryId}/attachments/${name}`;
}

/** The Markdown to insert for an uploaded file: an image embed or a plain link. */
export function uploadMarkdown(name: string, mimeType: string, link: string): string {
  const label = name.replace(/\.[^.]*$/, "").replace(/[[\]\\\n]/g, "") || "file";
  return mimeType.startsWith("image/") ? `![${label}](${link})` : `[${label}](${link})`;
}

/** Whether an upload is embedded at the caret (images) or appended to the end of the note (other files). */
export function isInlineUpload(mimeType: string): boolean {
  return mimeType.startsWith("image/");
}

/**
 * The text to append to `text` so that `block` ends up as a paragraph of its
 * own at the end of the note, followed by a newline.
 */
export function appendBlock(text: string, block: string): string {
  const sep = text === "" || text.endsWith("\n\n") ? "" : text.endsWith("\n") ? "\n" : "\n\n";
  return `${sep}${block}\n`;
}

const FENCE_RE = /^ {0,3}(`{3,}|~{3,})/;
const INLINE_LINK_RE = /(\]\(\s*)(<[^>\n]*>|[^\s)]+)/g;
const REF_DEF_RE = /^( {0,3}\[[^\]\n]+\]:[ \t]*)(<[^>\n]*>|\S+)/;

/** The stored name a link from `folder` points to in the category's _attachments/, or null. */
function attachmentTarget(folder: string, target: string): { name: string; suffix: string } | null {
  const cut = target.search(/[?#]/);
  const path = cut >= 0 ? target.slice(0, cut) : target;
  const suffix = cut >= 0 ? target.slice(cut) : "";
  if (!path.includes("_attachments/") || path.startsWith("/") || path.includes(":")) return null;
  let pathname: string;
  try {
    pathname = new URL(path, `http://x/c/${folder ? `${folder}/` : ""}`).pathname;
  } catch {
    return null;
  }
  if (!pathname.startsWith(ATTACHMENTS_PREFIX)) return null;
  const name = pathname.slice(ATTACHMENTS_PREFIX.length);
  return name === "" || name.includes("/") ? null : { name, suffix };
}

/**
 * Rewrites the attachment links of a document that moves from folder `from`
 * to folder `to`. Mirrors notes.RebaseAttachmentLinks on the server, which
 * does the same on save; the client uses it for text typed while that save
 * was in flight.
 */
export function rebaseAttachmentLinks(content: string, from: string, to: string): string {
  if (from === to || !content.includes("_attachments/")) return content;
  const swap = (target: string): string | null => {
    const angled = target.startsWith("<");
    const t = attachmentTarget(from, angled ? target.slice(1, -1) : target);
    if (!t) return null;
    const link = relativeFromFolder(to, `_attachments/${t.name}`) + t.suffix;
    return angled ? `<${link}>` : link;
  };
  let fence = "";
  return content
    .split("\n")
    .map((line) => {
      const f = FENCE_RE.exec(line);
      if (f) {
        const marker = f[1] ?? "";
        const char = marker.charAt(0);
        if (fence === "") fence = marker;
        else if (
          char === fence.charAt(0) &&
          marker.length >= fence.length &&
          line.trim().replaceAll(char, "") === ""
        ) {
          fence = "";
        }
        return line;
      }
      if (fence !== "") return line;
      return line
        .replace(REF_DEF_RE, (m, lead: string, target: string) => {
          const s = swap(target);
          return s === null ? m : lead + s;
        })
        .replace(INLINE_LINK_RE, (m, lead: string, target: string) => {
          const s = swap(target);
          return s === null ? m : lead + s;
        });
    })
    .join("\n");
}
