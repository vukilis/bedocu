// /tags search params: ?tag=<name>&project=<id>&type=<doc type>. Pure, so
// the route stays tiny.
import { isDocType } from "@/features/documents/doc-types";
import type { DocType } from "@/lib/api/types";

export interface TagsSearch {
  tag?: string;
  project?: number;
  type?: DocType;
}

const TAG_RE = /^[a-z0-9][a-z0-9_/-]{0,49}$/;

export function parseTagsSearch(search: Record<string, unknown>): TagsSearch {
  const out: TagsSearch = {};
  const tag = typeof search.tag === "string" ? search.tag.replace(/^#/, "").toLowerCase() : "";
  if (TAG_RE.test(tag)) out.tag = tag;
  const project = Number(search.project);
  if (Number.isInteger(project) && project > 0) out.project = project;
  if (isDocType(search.type)) out.type = search.type;
  return out;
}
