import type { AdminShare } from "@/lib/api/types";
import { dateInputToMs } from "@/lib/datetime";

// Admin → Public links helpers (v6.0.0). The list of one state (live,
// expired, revoked) is loaded whole, so project, creator and the search
// field filter on the client.

export interface ShareListFilter {
  /** Matched against the note title, project name and creator (case-insensitive). */
  q: string;
  /** 0 = every project. */
  projectId: number;
  /** 0 = anyone; -1 = a deleted user. */
  creatorId: number;
}

export function filterShares(shares: readonly AdminShare[], f: ShareListFilter): AdminShare[] {
  const q = f.q.trim().toLowerCase();
  return shares.filter((s) => {
    if (f.projectId && s.project_id !== f.projectId) return false;
    if (
      f.creatorId === -1 ? s.created_by !== null : f.creatorId && s.created_by?.id !== f.creatorId
    ) {
      return false;
    }
    if (!q) return true;
    return [s.document_title, s.project_name, s.created_by?.username ?? ""].some((t) =>
      t.toLowerCase().includes(q),
    );
  });
}

export interface Option {
  id: number;
  label: string;
}

/** The projects and creators in a list, sorted by name (filter choices). */
export function shareFilterOptions(shares: readonly AdminShare[]): {
  projects: Option[];
  creators: Option[];
} {
  const projects = new Map<number, string>();
  const creators = new Map<number, string>();
  for (const s of shares) {
    projects.set(s.project_id, s.project_name);
    creators.set(s.created_by?.id ?? -1, s.created_by?.username ?? "deleted user");
  }
  const sorted = (m: Map<number, string>) =>
    [...m].map(([id, label]) => ({ id, label })).sort((a, b) => a.label.localeCompare(b.label));
  return { projects: sorted(projects), creators: sorted(creators) };
}

/** Expiry presets of the "Change expiry" dialog, in days from now (0 = never). */
export const EXPIRY_PRESETS: readonly { days: number; label: string }[] = [
  { days: 1, label: "1 day" },
  { days: 7, label: "7 days" },
  { days: 30, label: "30 days" },
  { days: 90, label: "90 days" },
  { days: 0, label: "Never" },
];

const DAY = 24 * 60 * 60 * 1000;

/** The expiry of a preset (null = never). */
export function presetExpiry(days: number, now = Date.now()): number | null {
  return days > 0 ? now + days * DAY : null;
}

/**
 * The expiry of an <input type="date"> value: the end of that local day.
 * A string is a problem to show (empty, invalid or not in the future).
 */
export function dateExpiry(value: string, now = Date.now()): number | string {
  const ms = dateInputToMs(value, true);
  if (ms === undefined) return "Pick a date.";
  if (ms <= now) return "Pick a date in the future.";
  return ms;
}

/** "YYYY-MM-DD" of a time in local time (the date input's value). */
export function toDateInput(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}
