import type { ScopeInfo } from "@/lib/api/types";

// Helpers of Settings → API keys (no React: tested on their own).

/** What a key may do with one resource. */
export type ScopeLevel = "none" | "read" | "write";

const LABELS: Record<string, { label: string; hint: string }> = {
  documents: { label: "Notes", hint: "Content, versions, locks and backlinks" },
  projects: { label: "Projects", hint: "Projects and who has access to them" },
  collections: { label: "Collections", hint: "Collections and folders" },
  templates: { label: "Templates", hint: "Note templates" },
  tags: { label: "Tags", hint: "Tag lists, rename and remove" },
  attachments: { label: "Attachments", hint: "Files and images in projects" },
  shares: { label: "Public links", hint: "Links anyone can open" },
  search: { label: "Search", hint: "Full-text search with excerpts" },
  archive: { label: "Archive", hint: "Archived notes: restore, delete for good" },
  notifications: { label: "Notifications", hint: "Your notifications and followed notes" },
  me: { label: "Your account", hint: "Profile, preferences and activity log" },
  users: { label: "Avatars", hint: "Profile pictures of other users" },
  emojis: { label: "Custom emojis", hint: "Emoji list and images" },
  meta: { label: "App info", hint: "Version, settings, names of users and groups" },
};

/** The display name and explanation of a resource; unknown ones show their id. */
export function resourceLabel(resource: string): { label: string; hint: string } {
  return LABELS[resource] ?? { label: resource, hint: "" };
}

/** The scope names of the picked levels, in the server's resource order. */
export function scopesOf(infos: ScopeInfo[], levels: Record<string, ScopeLevel>): string[] {
  return infos.flatMap(({ resource, write }) => {
    const level = levels[resource] ?? "none";
    if (level === "none") return [];
    return [`${resource}:${level === "write" && write ? "write" : "read"}`];
  });
}

/** Every resource at one level ("write" falls back to read where there is no write). */
export function allLevels(infos: ScopeInfo[], level: ScopeLevel): Record<string, ScopeLevel> {
  return Object.fromEntries(
    infos.map((i) => [i.resource, level === "write" && !i.write ? "read" : level]),
  );
}

/** "Notes: read & write" for "documents:write". */
export function scopeText(scope: string): string {
  const [resource = "", access] = scope.split(":");
  return `${resourceLabel(resource).label}: ${access === "write" ? "read & write" : "read"}`;
}

const DAY = 24 * 60 * 60 * 1000;

/** The expiry choices in days, as Select values; "never" = no expiry. */
export function expiryOptions(maxDays: number): { value: string; label: string }[] {
  const days = [7, 30, 90, 180, 365].filter((d) => d <= maxDays);
  return [
    ...days.map((d) => ({ value: String(d), label: d === 365 ? "1 year" : `${d} days` })),
    { value: "never", label: "No expiry" },
  ];
}

/** Unix ms of an expiry choice; null = never. */
export function expiryAt(value: string, now: number): number | null {
  return value === "never" ? null : now + Number(value) * DAY;
}
