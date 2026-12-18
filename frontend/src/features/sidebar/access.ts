// Pure helpers of the project/collection side panel's Permissions tab.
import type {
  AccessLevel,
  AclAccess,
  CollectionPermissions,
  PermissionBinding,
  PermissionGroup,
  PermissionRole,
  PermissionUser,
  ProjectPermissions,
} from "@/lib/api/types";

interface AccessInfo<L extends AclAccess = AclAccess> {
  level: L;
  label: string;
  /** What the level lets a subject's users do. */
  description: string;
}

/** Role access levels, lowest first (roles never manage). */
export const ACCESS_LEVELS: readonly AccessInfo<AccessLevel>[] = [
  { level: "view", label: "View", description: "Titles only, no content" },
  { level: "read", label: "Read", description: "Read content" },
  { level: "write", label: "Write", description: "Read, create and edit notes" },
];

/** User and group access levels, lowest first: the role levels plus Manage. */
export const ACL_LEVELS: readonly AccessInfo[] = [
  ...ACCESS_LEVELS,
  { level: "manage", label: "Manage", description: "Write, plus permissions and appearance" },
];

/** Label of an access level ("Read"); unknown values read as View, the lowest. */
export function accessLabel(level: string): string {
  return ACL_LEVELS.find((a) => a.level === level)?.label ?? "View";
}

/** A Select value as a role access level (anything unknown is View, the lowest). */
export function parseAccess(value: string): AccessLevel {
  return value === "write" || value === "read" ? value : "view";
}

/** A Select value as a user/group access level (anything unknown is View). */
export function parseAclAccess(value: string): AclAccess {
  return value === "manage" ? value : parseAccess(value);
}

/** Roles not bound yet (the ones "Add role" / "Add override" can offer). */
export function unboundRoles(
  roles: readonly PermissionRole[],
  bindings: readonly PermissionBinding[],
): PermissionRole[] {
  const bound = new Set(bindings.map((b) => b.role_id));
  return roles.filter((r) => !bound.has(r.id));
}

/** -1, 0 or 1: does `to` narrow, keep or widen `from`? */
export function compareAccess(from: AclAccess, to: AclAccess): number {
  const rank = (l: AclAccess) => ACL_LEVELS.findIndex((a) => a.level === l);
  return Math.sign(rank(to) - rank(from));
}

// ---------------------------------------------------------------- subjects

/** Who an entry grants access to. */
export type SubjectKind = "role" | "user" | "group";

/** One role binding, user entry or group entry, in one shape for the list. */
export interface SubjectEntry {
  kind: SubjectKind;
  id: number;
  /** Role or group name; a user's display name (else username). */
  name: string;
  /** "@username" for users. */
  detail?: string;
  access: AclAccess;
}

/** "role:3", unique across kinds (React keys, lookups). */
export function subjectKey(s: Pick<SubjectEntry, "kind" | "id">): string {
  return `${s.kind}:${s.id}`;
}

export const roleEntry = (b: PermissionBinding): SubjectEntry => ({
  kind: "role",
  id: b.role_id,
  name: b.role_name,
  access: b.access,
});

export const userEntry = (u: PermissionUser): SubjectEntry => ({
  kind: "user",
  id: u.user_id,
  name: u.display_name || u.username,
  detail: `@${u.username}`,
  access: u.access,
});

export const groupEntry = (g: PermissionGroup): SubjectEntry => ({
  kind: "group",
  id: g.group_id,
  name: g.group_name,
  access: g.access,
});

const KIND_ORDER: Record<SubjectKind, number> = { role: 0, group: 1, user: 2 };

function sortEntries(list: SubjectEntry[]): SubjectEntry[] {
  return list.sort(
    (a, b) =>
      KIND_ORDER[a.kind] - KIND_ORDER[b.kind] ||
      a.name.localeCompare(b.name, undefined, { sensitivity: "base" }),
  );
}

/** Every entry of a project in one list: roles, then groups, then users, each by name. */
export function projectEntries(p: ProjectPermissions): SubjectEntry[] {
  return sortEntries([
    ...p.bindings.map(roleEntry),
    ...(p.groups ?? []).map(groupEntry),
    ...(p.users ?? []).map(userEntry),
  ]);
}

/** A collection's inherited (project) entries and its overrides, each in one list. */
export function collectionEntries(c: CollectionPermissions): {
  inherited: SubjectEntry[];
  overrides: SubjectEntry[];
} {
  return {
    inherited: sortEntries([
      ...c.inherited.map(roleEntry),
      ...(c.inherited_groups ?? []).map(groupEntry),
      ...(c.inherited_users ?? []).map(userEntry),
    ]),
    overrides: sortEntries([
      ...c.overrides.map(roleEntry),
      ...(c.override_groups ?? []).map(groupEntry),
      ...(c.override_users ?? []).map(userEntry),
    ]),
  };
}

/** A subject's access on a collection: from the project, and the override if any. */
export interface CollectionAccessRow extends SubjectEntry {
  inherited: AclAccess;
  override: AclAccess | null;
  /** What applies in the collection: the override, else the project entry. */
  effective: AclAccess;
}

/**
 * Merges a collection's inherited entries with its overrides, per subject. An
 * override without a project entry has no effect (the server deletes them
 * with the entry), so it is left out.
 */
export function collectionAccessRows(
  inherited: readonly SubjectEntry[],
  overrides: readonly SubjectEntry[],
): CollectionAccessRow[] {
  const bySubject = new Map(overrides.map((o) => [subjectKey(o), o.access]));
  return inherited.map((e) => {
    const override = bySubject.get(subjectKey(e)) ?? null;
    return { ...e, inherited: e.access, override, effective: override ?? e.access };
  });
}

/** Entries of `candidates` that `taken` has no entry for (same kind and id). */
export function withoutEntries<T extends Pick<SubjectEntry, "kind" | "id">>(
  candidates: readonly T[],
  taken: readonly Pick<SubjectEntry, "kind" | "id">[],
): T[] {
  const have = new Set(taken.map(subjectKey));
  return candidates.filter((c) => !have.has(subjectKey(c)));
}
