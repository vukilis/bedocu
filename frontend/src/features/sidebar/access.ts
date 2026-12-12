// Pure helpers of the project/collection side panel's Permissions tab.
import type { AccessLevel, PermissionBinding, PermissionRole } from "@/lib/api/types";

interface AccessInfo {
  level: AccessLevel;
  label: string;
  /** What the level lets a role's users do. */
  description: string;
}

/** Access levels, lowest first. */
export const ACCESS_LEVELS: readonly AccessInfo[] = [
  { level: "view", label: "View", description: "Titles only, no content" },
  { level: "read", label: "Read", description: "Read content" },
  { level: "write", label: "Write", description: "Read, create and edit notes" },
];

/** Label of an access level ("Read"); unknown values read as View, the lowest. */
export function accessLabel(level: string): string {
  return ACCESS_LEVELS.find((a) => a.level === level)?.label ?? "View";
}

/** A Select value as an access level (anything unknown is View, the lowest). */
export function parseAccess(value: string): AccessLevel {
  return value === "write" || value === "read" ? value : "view";
}

/** Roles not bound yet (the ones "Add role" / "Add override" can offer). */
export function unboundRoles(
  roles: readonly PermissionRole[],
  bindings: readonly PermissionBinding[],
): PermissionRole[] {
  const bound = new Set(bindings.map((b) => b.role_id));
  return roles.filter((r) => !bound.has(r.id));
}

/** A role's access on a collection: from the project, and the override if any. */
export interface CollectionAccessRow {
  role_id: number;
  role_name: string;
  inherited: AccessLevel;
  override: AccessLevel | null;
  /** What applies in the collection: the override, else the project binding. */
  effective: AccessLevel;
}

/**
 * Merges a collection's inherited bindings with its overrides, by role name
 * as the server sorts them. An override without a project binding has no
 * effect (the server deletes them with the binding), so it is left out.
 */
export function collectionAccessRows(
  inherited: readonly PermissionBinding[],
  overrides: readonly PermissionBinding[],
): CollectionAccessRow[] {
  const byRole = new Map(overrides.map((o) => [o.role_id, o.access]));
  return inherited.map((b) => {
    const override = byRole.get(b.role_id) ?? null;
    return {
      role_id: b.role_id,
      role_name: b.role_name,
      inherited: b.access,
      override,
      effective: override ?? b.access,
    };
  });
}

/** -1, 0 or 1: does `to` narrow, keep or widen `from`? */
export function compareAccess(from: AccessLevel, to: AccessLevel): number {
  const rank = (l: AccessLevel) => ACCESS_LEVELS.findIndex((a) => a.level === l);
  return Math.sign(rank(to) - rank(from));
}
