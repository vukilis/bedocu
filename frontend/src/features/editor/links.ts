// Attachment link helpers (kept apart from markdown.ts so the editor route
// can use them without pulling markdown-it into its chunk).
import type { DocType } from "@/lib/api/types";

/** Where a document lives, to resolve relative attachment links. */
export interface RenderEnv {
  projectId: number | null;
  /**
   * The note's directory relative to the project ("" = its root):
   * [<collection-slug>/][<folder>], e.g. "guide/api/v2".
   */
  dir: string;
  /**
   * URL prefix that serves attachments by stored name instead of the
   * project API (public share pages: /api/v1/public/shares/<token>/attachments/).
   */
  attachmentBase?: string;
  /**
   * The note's directory under notes/ ("<project-slug>/<dir>"): relative
   * links to other notes' .md files become in-app /docs/... links. Unset on
   * the public share page, where such links are rendered without a target.
   */
  noteDir?: string;
  /** Lower-case usernames rendered as mention chips when written as "@name". */
  mentions?: ReadonlySet<string>;
  /** My username (lower case): my mentions are highlighted. */
  me?: string;
  /** The note's type: install notes number their shell steps, diagram notes label diagram sources. */
  docType?: DocType;
  /** Custom emojis: name → image URL; ":name:" of one renders as its image. */
  emojis?: ReadonlyMap<string, string>;
  /**
   * Embed providers that are on: their addresses become cards the Preview
   * can load. Unset (exports): embeds are plain links.
   */
  embeds?: readonly string[];
}

/**
 * Number of "../" a document in `dir` (relative to the project, collection
 * included) needs to reach its project root, where _attachments/ lives
 * (AGENTS.md: attachments are linked relative to the document file).
 */
export function dirDepth(dir: string): number {
  return dir.split("/").filter((s) => s.trim() !== "").length;
}

/** The relative Markdown link from a document in `dir` to a project path like "_attachments/x.png". */
export function relativeFromDir(dir: string, projectPath: string): string {
  return "../".repeat(dirDepth(dir)) + projectPath;
}

const ATTACHMENTS_PREFIX = "/c/_attachments/";

/**
 * Maps a relative link that points into the project's _attachments/ to the
 * API URL that serves it; anything else is returned unchanged.
 */
export function resolveAttachmentUrl(href: string, env: RenderEnv | undefined): string {
  if (
    !env ||
    (env.projectId === null && !env.attachmentBase) ||
    href === "" ||
    /^[a-z][a-z0-9+.-]*:|^[/#?]/i.test(href)
  ) {
    return href;
  }
  let url: URL;
  try {
    const base = `http://x/c/${env.dir ? `${env.dir.replace(/\/+$/, "")}/` : ""}`;
    url = new URL(href, base);
  } catch {
    return href;
  }
  if (!url.pathname.startsWith(ATTACHMENTS_PREFIX)) return href;
  const name = url.pathname.slice(ATTACHMENTS_PREFIX.length);
  if (name === "" || name.includes("/")) return href;
  if (env.attachmentBase) return env.attachmentBase + name;
  return `/api/v1/projects/${env.projectId}/attachments/${name}`;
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

/** The stored name a link from `dir` points to in the project's _attachments/, or null. */
function attachmentTarget(dir: string, target: string): { name: string; suffix: string } | null {
  const cut = target.search(/[?#]/);
  const path = cut >= 0 ? target.slice(0, cut) : target;
  const suffix = cut >= 0 ? target.slice(cut) : "";
  if (!path.includes("_attachments/") || path.startsWith("/") || path.includes(":")) return null;
  let pathname: string;
  try {
    pathname = new URL(path, `http://x/c/${dir ? `${dir}/` : ""}`).pathname;
  } catch {
    return null;
  }
  if (!pathname.startsWith(ATTACHMENTS_PREFIX)) return null;
  const name = pathname.slice(ATTACHMENTS_PREFIX.length);
  return name === "" || name.includes("/") ? null : { name, suffix };
}

/**
 * Rewrites the attachment links of a document that moves from dir `from`
 * to dir `to` (both relative to the project, collection included). Mirrors notes.RebaseAttachmentLinks on the server, which
 * does the same on save; the client uses it for text typed while that save
 * was in flight.
 */
export function rebaseAttachmentLinks(content: string, from: string, to: string): string {
  if (from === to || !content.includes("_attachments/")) return content;
  return mapLinkTargets(content, (target) => {
    const t = attachmentTarget(from, target);
    return t ? relativeFromDir(to, `_attachments/${t.name}`) + t.suffix : null;
  });
}

/** The stored names of the attachments content (written from `dir`) links to, outside fenced code. */
export function attachmentNames(content: string, dir: string): string[] {
  if (!content.includes("_attachments/")) return [];
  const names = new Set<string>();
  mapLinkTargets(content, (target) => {
    const t = attachmentTarget(dir, target);
    if (t) names.add(t.name);
    return null;
  });
  return [...names];
}

/**
 * Calls fn with the target of every inline link, image and reference
 * definition outside fenced code (without the <> of an angle-bracketed
 * target); a non-null result replaces the target. Mirrors notes.mapLinkTargets.
 */
export function mapLinkTargets(content: string, fn: (target: string) => string | null): string {
  const swap = (target: string): string | null => {
    const angled = target.startsWith("<");
    const out = fn(angled ? target.slice(1, -1) : target);
    if (out === null) return null;
    return angled ? `<${out}>` : out;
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

// ---------------------------------------------------------------- note links
// A note links to another with a relative link to its file
// ("../api/plan.md"), resolved against the note's directory under notes/
// ("<project-slug>/<dir>"). Mirrors internal/notes/refs.go.

const SLUG_RE = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
const MAX_FOLDER_DEPTH = 8;

/**
 * The directory under notes/ of a note in project `projectSlug` whose dir
 * (relative to the project, collection included) is `dir` ("ideas/guide/api").
 */
export function noteDir(projectSlug: string, dir: string): string {
  return dir ? `${projectSlug}/${dir}` : projectSlug;
}

/**
 * The notes/-relative path ("ideas/api/plan.md") a link from a note in `dir`
 * points to, plus its "#fragment"/"?query", or null if it can't name a note.
 */
export function noteLinkTarget(
  dir: string,
  target: string,
): { path: string; suffix: string } | null {
  const cut = target.search(/[?#]/);
  const t = cut >= 0 ? target.slice(0, cut) : target;
  const suffix = cut >= 0 ? target.slice(cut) : "";
  if (!t.endsWith(".md") || t.startsWith("/") || /[:\\]/.test(t)) return null;
  const out: string[] = [];
  for (const seg of [...dir.split("/"), ...t.split("/")]) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") {
      if (out.length === 0) return null;
      out.pop();
    } else out.push(seg);
  }
  // project, collection, folders, file
  if (out.length < 2 || out.length > MAX_FOLDER_DEPTH + 3) return null;
  const last = out.length - 1;
  out[last] = (out[last] ?? "").slice(0, -3);
  if (!out.every((s) => SLUG_RE.test(s))) return null;
  out[last] += ".md";
  return { path: out.join("/"), suffix };
}

/** The relative link from a note in `dir` to the note file at `path`. */
export function relativeNoteLink(dir: string, path: string): string {
  const from = dir.split("/");
  const to = path.split("/");
  let i = 0;
  while (i < from.length && i < to.length - 1 && from[i] === to[i]) i++;
  return "../".repeat(from.length - i) + to.slice(i).join("/");
}

/** The in-app URL ("/docs/ideas/api/plan#goals") of a note link from `dir`, or null. */
export function noteHref(dir: string, target: string): string | null {
  const t = noteLinkTarget(dir, target);
  if (!t) return null;
  const segs = t.path.slice(0, -3).split("/");
  return `/docs/${segs.map(encodeURIComponent).join("/")}${t.suffix}`;
}

/** Rebases the note links of content written in `fromDir` for a note in `toDir` (see notes.rewriteNoteLinks). */
export function rebaseNoteLinks(content: string, fromDir: string, toDir: string): string {
  if (fromDir === toDir || !content.includes(".md")) return content;
  return mapLinkTargets(content, (target) => {
    const t = noteLinkTarget(fromDir, target);
    return t ? relativeNoteLink(toDir, t.path) + t.suffix : null;
  });
}
