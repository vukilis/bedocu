// Imported by the /settings and /admin route files (validateSearch), which
// are part of the entry chunk: keep this file free of icons and components
// (they would pull the lazy "icons" chunk into the entry). Icons live in
// section-icons.ts.

export interface Section<T extends string = string> {
  value: T;
  label: string;
}

/** Settings tabs, in order; the first one is the default (no `?tab=`). */
export const SETTINGS_SECTIONS = [
  { value: "profile", label: "Profile" },
  { value: "security", label: "Security" },
  { value: "preferences", label: "Preferences" },
  { value: "shortcuts", label: "Shortcuts" },
  { value: "projects", label: "Projects" },
  { value: "collections", label: "Collections" },
  { value: "templates", label: "Templates" },
  { value: "tags", label: "Tags" },
  { value: "sessions", label: "Sessions" },
  { value: "logs", label: "Logs" },
  { value: "account", label: "Account" },
  { value: "archive", label: "Archive" },
  { value: "attachments", label: "Attachments" },
  { value: "api-keys", label: "API keys" },
  { value: "webhooks", label: "Webhooks" },
  { value: "apps", label: "Authorized apps" },
  { value: "api-docs", label: "API docs" },
  { value: "about", label: "About" },
] as const satisfies readonly Section[];

/** Admin tabs, in order; the first one is the default (no `?tab=`). */
export const ADMIN_SECTIONS = [
  { value: "dashboard", label: "Dashboard" },
  { value: "users", label: "Users" },
  { value: "roles", label: "Roles" },
  { value: "groups", label: "Groups" },
  { value: "projects", label: "Projects" },
  { value: "shares", label: "Public links" },
  { value: "emojis", label: "Emojis" },
  { value: "authentication", label: "Authentication" },
  { value: "applications", label: "Applications" },
  { value: "integrations", label: "Integrations" },
  { value: "blacklist", label: "Blacklist" },
  { value: "logs", label: "Logs" },
] as const satisfies readonly Section[];

export type SettingsTab = (typeof SETTINGS_SECTIONS)[number]["value"];
export type AdminTab = (typeof ADMIN_SECTIONS)[number]["value"];

/**
 * How the Settings sidebar groups its tabs (decided 2026-12-13): personal
 * settings, then content the user manages, then developer tools (v9.0.0),
 * then About on its own (SETTINGS_FOOTER_TAB). "Content", not "Workspace" (decided 2026-12-13).
 */
export const SETTINGS_NAV: readonly { label: string; tabs: readonly SettingsTab[] }[] = [
  {
    label: "Settings",
    tabs: ["profile", "security", "preferences", "shortcuts", "sessions", "logs", "account"],
  },
  {
    label: "Content",
    tabs: ["projects", "collections", "templates", "tags", "archive", "attachments"],
  },
  {
    label: "Developer",
    tabs: ["api-keys", "webhooks", "apps", "api-docs"],
  },
];

/** Shown below the groups, on its own. */
export const SETTINGS_FOOTER_TAB: SettingsTab = "about";

/** Which section list the sidebar shows for a path, if any. */
export function sectionAreaOf(pathname: string): "settings" | "admin" | null {
  const p = pathname.replace(/\/+$/, "");
  if (p === "/settings") return "settings";
  if (p === "/admin") return "admin";
  return null;
}
