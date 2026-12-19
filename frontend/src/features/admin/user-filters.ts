import type { AdminBulkAction, AdminBulkResult, AdminUserFilter } from "@/lib/api/types";

// Admin → Users: the filter bar, the query string it becomes, row
// selection and bulk results (v6.0.0). Pure helpers, tested in
// user-filters.test.ts.

/** Select value meaning "no filter". */
export const ANY = "any";

/** What the filter bar holds (select values are strings). */
export interface UserFilterState {
  q: string;
  status: typeof ANY | "active" | "disabled";
  /** Role id or ANY. */
  role: string;
  /** Group id or ANY. */
  group: string;
  totp: typeof ANY | "on" | "off";
  lastLogin: typeof ANY | "never" | "30" | "90";
}

export const EMPTY_FILTER: UserFilterState = {
  q: "",
  status: ANY,
  role: ANY,
  group: ANY,
  totp: ANY,
  lastLogin: ANY,
};

/** True when any filter narrows the list. */
export function isFiltered(f: UserFilterState): boolean {
  return (
    f.q.trim() !== "" ||
    f.status !== ANY ||
    f.role !== ANY ||
    f.group !== ANY ||
    f.totp !== ANY ||
    f.lastLogin !== ANY
  );
}

function positiveId(v: string): number | undefined {
  const n = Number(v);
  return Number.isInteger(n) && n > 0 ? n : undefined;
}

/** The API filter of a filter bar state (absent = any). */
export function toApiFilter(f: UserFilterState): AdminUserFilter {
  const out: AdminUserFilter = {};
  const q = f.q.trim();
  if (q) out.q = q;
  if (f.status !== ANY) out.status = f.status;
  const role = positiveId(f.role);
  if (role) out.role_id = role;
  const group = positiveId(f.group);
  if (group) out.group_id = group;
  if (f.totp !== ANY) out.totp = f.totp;
  if (f.lastLogin !== ANY) out.last_login = f.lastLogin;
  return out;
}

/** Header checkbox state for the visible rows. */
export function selectionState(
  selected: ReadonlySet<number>,
  visible: readonly number[],
): boolean | "indeterminate" {
  const n = visible.filter((id) => selected.has(id)).length;
  if (n === 0) return false;
  return n === visible.length ? true : "indeterminate";
}

/** Header checkbox click: select every visible row, or clear them when all are selected. */
export function toggleAllVisible(
  selected: ReadonlySet<number>,
  visible: readonly number[],
): Set<number> {
  const next = new Set(selected);
  const all = visible.length > 0 && visible.every((id) => next.has(id));
  for (const id of visible) {
    if (all) next.delete(id);
    else next.add(id);
  }
  return next;
}

/** Selected ids that are still in the list (filters may hide some). */
export function visibleSelection(
  selected: ReadonlySet<number>,
  visible: readonly number[],
): number[] {
  return visible.filter((id) => selected.has(id));
}

export interface BulkSummary {
  done: number;
  failed: { id: number; name: string; message: string }[];
}

/** Splits bulk results into a count of successes and named failures. */
export function summarizeBulk(
  results: readonly AdminBulkResult[],
  names: ReadonlyMap<number, string>,
): BulkSummary {
  const out: BulkSummary = { done: 0, failed: [] };
  for (const r of results) {
    if (r.ok) {
      out.done++;
      continue;
    }
    out.failed.push({
      id: r.id,
      name: names.get(r.id) ?? `#${r.id}`,
      message: r.message ?? r.error ?? "Failed",
    });
  }
  return out;
}

/** Past-tense label of a bulk action for the result message. */
export function bulkActionDone(action: AdminBulkAction): string {
  switch (action) {
    case "disable":
      return "Disabled";
    case "enable":
      return "Enabled";
    case "add_role":
      return "Role added to";
    case "remove_role":
      return "Role removed from";
    case "add_group":
      return "Added to the group:";
    case "revoke_sessions":
      return "Signed out";
  }
}

/** "1 user" / "3 users". */
export function usersCount(n: number): string {
  return `${n} ${n === 1 ? "user" : "users"}`;
}
