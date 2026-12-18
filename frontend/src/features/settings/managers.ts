// Pure helpers of the Settings managers (Projects, Collections, Templates).
import { fold } from "@/features/templates/filter";
import type { Collection, Project, Template } from "@/lib/api/types";

export type ProjectAccess = "Owner" | "Admin" | "Manage" | "Write" | "Read" | "View";

/** The user's access to a project at its root, as a badge label. */
export function projectAccess(
  p: Pick<Project, "owned" | "can_rename" | "can_manage" | "can_write" | "can_read">,
): ProjectAccess {
  if (p.owned) return "Owner";
  // Rename/delete: owner or admin; manage alone comes from a manage entry (v5.1.0).
  if (p.can_rename) return "Admin";
  if (p.can_manage) return "Manage";
  if (p.can_write) return "Write";
  if (p.can_read) return "Read";
  return "View";
}

/** The user's effective access inside a collection, as a badge label. */
export function collectionAccess(
  c: Pick<Collection, "can_manage" | "can_write" | "can_read">,
): ProjectAccess {
  if (c.can_manage) return "Manage";
  if (c.can_write) return "Write";
  if (c.can_read) return "Read";
  return "View";
}

/** Items whose name contains every word of query (case and accents ignored), sorted by name. */
export function filterByName<T extends { name: string }>(list: readonly T[], query: string): T[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  return list
    .filter((x) => {
      const hay = fold(x.name);
      return words.every((w) => hay.includes(w));
    })
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }));
}

/**
 * The project the Collections tab shows: the requested one if visible, else
 * the first whose root the user can write, else the first visible one.
 */
export function collectionsProject(
  projects: readonly Pick<Project, "id" | "can_write">[],
  requested: number | undefined,
): number | null {
  if (requested !== undefined && projects.some((p) => p.id === requested)) return requested;
  return (projects.find((p) => p.can_write) ?? projects[0])?.id ?? null;
}

/**
 * Whether the Collections tab's requested project (from the URL) is stale:
 * the projects are loaded and it is not among them, so the tab fell back to
 * another one and the URL should drop it.
 */
export function isStaleProject(
  projects: readonly Pick<Project, "id">[] | undefined,
  requested: number | undefined,
): boolean {
  return (
    projects !== undefined && requested !== undefined && !projects.some((p) => p.id === requested)
  );
}

/** "all", "workspace" or "p<project id>". */
export type TemplateScope = string;

/** Scope filter options: All, Workspace (if any), then each project with templates, by name. */
export function templateScopes(
  templates: readonly Template[],
): { value: TemplateScope; label: string }[] {
  const projects = new Map<number, string>();
  let workspace = false;
  for (const t of templates) {
    if (t.project_id === null) workspace = true;
    else projects.set(t.project_id, t.project_name);
  }
  return [
    { value: "all", label: "All scopes" },
    ...(workspace ? [{ value: "workspace", label: "Workspace" }] : []),
    ...[...projects]
      .sort((a, b) => a[1].localeCompare(b[1], undefined, { sensitivity: "base" }))
      .map(([id, name]) => ({ value: `p${id}`, label: name })),
  ];
}

/** The project id of a project scope, else null (All, Workspace). */
export function scopeProjectId(scope: TemplateScope): number | null {
  const n = scope.startsWith("p") ? Number(scope.slice(1)) : Number.NaN;
  return Number.isInteger(n) && n > 0 ? n : null;
}

/** Templates in a scope whose name matches query, sorted by name. */
export function filterTemplatesByScope(
  templates: readonly Template[],
  scope: TemplateScope,
  query: string,
): Template[] {
  const pid = scopeProjectId(scope);
  const inScope = templates.filter((t) =>
    scope === "workspace" ? t.project_id === null : pid === null || t.project_id === pid,
  );
  return filterByName(inScope, query);
}
