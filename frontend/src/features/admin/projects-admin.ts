// Pure helpers of Admin → Projects, Groups, the effective access dialog and
// the dashboard's storage card (v6.0.0).
import type {
  AccessSource,
  AdminProject,
  AdminStatsStorage,
  EffectiveLevel,
  GroupMember,
} from "@/lib/api/types";

export type SharedFilter = "all" | "shared" | "private";
export type EmptyFilter = "all" | "empty" | "content";

export interface ProjectFilter {
  /** Matches the name, the directory slug and the owner's username. */
  q: string;
  /** Owner id; 0 = any owner. */
  owner: number;
  shared: SharedFilter;
  empty: EmptyFilter;
}

export const NO_PROJECT_FILTER: ProjectFilter = { q: "", owner: 0, shared: "all", empty: "all" };

/** Nothing blocks a delete: no notes (archived ones included) and no attachments. */
export function isEmptyProject(
  p: Pick<AdminProject, "document_count" | "archived_count" | "attachments_count">,
): boolean {
  return p.document_count === 0 && p.archived_count === 0 && p.attachments_count === 0;
}

/** The admin list filtered on the client (it is loaded whole), sorted by name. */
export function filterAdminProjects(
  rows: readonly AdminProject[],
  f: ProjectFilter,
): AdminProject[] {
  const q = f.q.trim().toLowerCase();
  return rows
    .filter(
      (p) =>
        (!q ||
          p.name.toLowerCase().includes(q) ||
          p.slug.includes(q) ||
          p.owner_username.toLowerCase().includes(q)) &&
        (f.owner === 0 || p.owner_id === f.owner) &&
        (f.shared === "all" || p.shared_with.length > 0 === (f.shared === "shared")) &&
        (f.empty === "all" || isEmptyProject(p) === (f.empty === "empty")),
    )
    .sort(
      (a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }) || a.id - b.id,
    );
}

/** Distinct owners of the rows, by username. */
export function projectOwners(rows: readonly AdminProject[]): { id: number; username: string }[] {
  const seen = new Map<number, string>();
  for (const p of rows) if (!seen.has(p.owner_id)) seen.set(p.owner_id, p.owner_username);
  return [...seen]
    .map(([id, username]) => ({ id, username }))
    .sort((a, b) => a.username.localeCompare(b.username));
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** What keeps a project from being deleted, e.g. "2 notes, 1 archived note"; "" when empty. */
export function deleteBlockers(
  p: Pick<AdminProject, "document_count" | "archived_count" | "attachments_count">,
): string {
  const parts: string[] = [];
  if (p.document_count) parts.push(plural(p.document_count, "note", "notes"));
  if (p.archived_count) parts.push(plural(p.archived_count, "archived note", "archived notes"));
  if (p.attachments_count) parts.push(plural(p.attachments_count, "attachment", "attachments"));
  return parts.join(", ");
}

export const LEVEL_LABELS: Record<EffectiveLevel, string> = {
  none: "No access",
  view: "View",
  read: "Read",
  write: "Write",
  manage: "Manage",
  full: "Full",
};

/** What a level allows, in a few words. */
export const LEVEL_HINTS: Record<EffectiveLevel, string> = {
  none: "The project stays hidden",
  view: "Sees the project and note titles, not the content",
  read: "Reads notes",
  write: "Creates and edits notes",
  manage: "Writes and manages permissions and appearance",
  full: "Everything, including rename and delete",
};

/** "Role Team · write (override)", "Admin", "Owner". */
export function sourceLabel(s: AccessSource): string {
  switch (s.kind) {
    case "admin":
      return "Admin";
    case "owner":
      return "Owner";
    default: {
      const kind = s.kind === "role" ? "Role" : s.kind === "user" ? "User" : "Group";
      return `${kind} ${s.name} · ${s.level}${s.override ? " (collection entry)" : ""}`;
    }
  }
}

/** Badge text and tooltip of a group member's source. */
export function memberSource(m: Pick<GroupMember, "source" | "source_name">): {
  label: string;
  title: string;
} {
  if (!m.source.startsWith("sso:")) return { label: "Admin", title: "Added by an admin" };
  return {
    label: m.source_name || "SSO",
    title: `Synced from ${m.source_name ? `the SSO provider ${m.source_name}` : "an SSO provider that no longer exists"}: the next sign-in through it may add it again`,
  };
}

export interface StoragePart {
  key: keyof AdminStatsStorage;
  label: string;
  bytes: number;
  /** Share of the total, 0..100. */
  percent: number;
}

const STORAGE_LABELS: Record<keyof AdminStatsStorage, string> = {
  notes: "Notes",
  attachments: "Attachments",
  archive: "Archive",
  database: "Database",
  data: "Other data",
};

/** The storage parts in display order with their share of the total. */
export function storageParts(s: AdminStatsStorage): { total: number; parts: StoragePart[] } {
  const keys: (keyof AdminStatsStorage)[] = ["notes", "attachments", "archive", "database", "data"];
  const total = keys.reduce((n, k) => n + s[k], 0);
  return {
    total,
    parts: keys.map((key) => ({
      key,
      label: STORAGE_LABELS[key],
      bytes: s[key],
      percent: total > 0 ? (s[key] / total) * 100 : 0,
    })),
  };
}
