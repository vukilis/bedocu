// TextBundle (textbundle.org, v2): text.md, info.json and assets/. The
// zipped form (TextPack) is what the export downloads.
import { mapLinkTargets } from "@/features/editor/links";

export const TEXTBUNDLE_INFO = {
  version: 2,
  type: "net.daringfireball.markdown",
  transient: false,
  creatorIdentifier: "bedocu",
} as const;

const ATTACHMENTS = "/c/_attachments/";

/** The stored name a link written from `dir` points to in the project's _attachments/, or null. */
function attachmentRef(dir: string, target: string): { name: string; suffix: string } | null {
  const cut = target.search(/[?#]/);
  const path = cut >= 0 ? target.slice(0, cut) : target;
  const suffix = cut >= 0 ? target.slice(cut) : "";
  if (!path.includes("_attachments/") || path.startsWith("/") || path.includes(":")) return null;
  let pathname: string;
  try {
    pathname = new URL(path, `http://x/c/${dir ? `${dir.replace(/\/+$/, "")}/` : ""}`).pathname;
  } catch {
    return null;
  }
  if (!pathname.startsWith(ATTACHMENTS)) return null;
  const name = pathname.slice(ATTACHMENTS.length);
  return name === "" || name.includes("/") ? null : { name, suffix };
}

/** The stored names of the attachments content (written from `dir`) links to, outside fenced code. */
export function bundleAttachments(content: string, dir: string): string[] {
  const names = new Set<string>();
  if (!content.includes("_attachments/")) return [];
  mapLinkTargets(content, (target) => {
    const ref = attachmentRef(dir, target);
    if (ref) names.add(ref.name);
    return null;
  });
  return [...names];
}

/**
 * text.md of the bundle: links to the attachments in `included` point into
 * assets/; everything else (note links included) stays as stored.
 */
export function bundleText(content: string, dir: string, included: ReadonlySet<string>): string {
  if (included.size === 0) return content;
  return mapLinkTargets(content, (target) => {
    const ref = attachmentRef(dir, target);
    return ref && included.has(ref.name) ? `assets/${ref.name}${ref.suffix}` : null;
  });
}
