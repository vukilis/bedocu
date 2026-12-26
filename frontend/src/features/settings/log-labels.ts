import { LOG_CATEGORIES, type LogCategory, type LogEntry } from "@/lib/api/types";

// Human-readable text for audit log entries. Unknown actions fall back to
// the raw action name, so a newer backend never breaks the table.

const LABELS: Record<string, string> = {
  "auth/login": "Signed in",
  "auth/login_failed": "Failed sign-in",
  "auth/login_rate_limited": "Sign-in blocked: too many attempts",
  "auth/logout": "Signed out",
  "auth/password_check_failed": "Wrong current password",
  "auth/password_check_rate_limited": "Password check blocked: too many attempts",
  "auth/admin_bootstrap": "First admin created",
  "auth/reset_admin": "Admin reset from the command line",
  "auth/reset_admin_create": "Admin created from the command line",
  "auth/signup_blocked": "Sign-up blocked by the blacklist",
  "auth/sso_group_sync": "Groups synced from an SSO provider",
  "auth/api_key_failed": "Refused an API key",
  "auth/oauth_grant": "Allowed an app",
  "auth/oauth_deny": "Refused an app",
  "auth/oauth_failed": "Refused an app's request",
  "auth/invite_accept": "Accepted an invite and set a password",
  "document/create": "Created a document",
  "document/update": "Saved a document",
  "document/archive": "Archived a document",
  "document/restore": "Restored a document from the archive",
  "document/delete": "Deleted a document permanently",
  "document/archive_expire": "An archived document was deleted after the retention period",
  "document/version_restore": "Restored a version",
  "document/lock_takeover": "Took over editing a note",
  "document/present_start": "Started presenting a note",
  "document/present_end": "Stopped presenting a note",
  "document/backup_download": "Downloaded a backup",
  "document/backup_import": "Imported a backup",
  "document/share_create": "Created a public link",
  "document/share_revoke": "Revoked a public link",
  "document/share_expire": "A public link expired",
  "document/content_blocked": "Save refused: blacklisted content",
  "document/content_flagged": "Saved flagged content",
  "document/tag_rename": "Renamed a tag",
  "document/tag_remove": "Removed a tag",
  "document/template_create": "Created a template",
  "document/template_update": "Saved a template",
  "document/template_delete": "Deleted a template",
  "project/create": "Created a project",
  "project/rename": "Renamed a project",
  "project/delete": "Deleted a project",
  "project/folder_rename": "Renamed a folder",
  "project/folder_move": "Moved a folder",
  "project/collection_create": "Created a collection",
  "project/collection_rename": "Renamed a collection",
  "project/collection_move": "Moved a collection to another project",
  "project/collection_delete": "Deleted a collection",
  "project/permission_set": "Changed access",
  "project/permission_delete": "Removed access",
  "project/appearance_update": "Changed an icon or color",
  "settings/profile_update": "Updated the profile",
  "settings/username_change": "Changed the username",
  "settings/password_change": "Changed the password",
  "settings/avatar_update": "Changed the avatar",
  "settings/avatar_remove": "Removed the avatar",
  "settings/preferences_update": "Changed preferences",
  "settings/preferences_reset": "Reset preferences to the defaults",
  "settings/account_delete": "Deleted the account",
  "settings/passkey_add": "Added a passkey",
  "settings/passkey_rename": "Renamed a passkey",
  "settings/passkey_delete": "Deleted a passkey",
  "settings/api_key_create": "Created an API key",
  "settings/api_key_rename": "Renamed an API key",
  "settings/api_key_revoke": "Revoked an API key",
  "settings/oauth_grant_revoke": "Revoked an app's access",
  // Webhooks (v9.0.0).
  "settings/webhook_create": "Created a webhook",
  "settings/webhook_update": "Changed a webhook",
  "settings/webhook_delete": "Deleted a webhook",
  "settings/webhook_test": "Tested a webhook",
  "settings/webhook_secret_rotate": "Replaced a webhook's signing secret",
  "settings/webhook_redeliver": "Sent a webhook delivery again",
  "settings/webhook_auto_disable": "A webhook was switched off",
  "admin/webhook_create": "Created an instance-wide webhook",
  "admin/webhook_update": "Changed an instance-wide webhook",
  "admin/webhook_delete": "Deleted an instance-wide webhook",
  "admin/webhook_test": "Tested an instance-wide webhook",
  "admin/webhook_secret_rotate": "Replaced an instance-wide webhook's signing secret",
  "admin/webhook_redeliver": "Sent an instance-wide webhook delivery again",
  "admin/webhook_auto_disable": "An instance-wide webhook was switched off",
  "session/revoke": "Signed out a session",
  "session/revoke_others": "Signed out all other sessions",
  "attachment/upload": "Uploaded an attachment",
  "attachment/delete": "Deleted an attachment",
  "admin/user_create": "Created a user",
  "admin/user_roles": "Changed a user's roles",
  "admin/user_disable": "Disabled a user",
  "admin/user_enable": "Enabled a user",
  "admin/user_password_reset": "Reset a user's password",
  "admin/user_invite": "Sent an invite",
  "admin/user_email_verify": "Changed a user's email verification",
  "admin/user_delete": "Deleted a user",
  "admin/embed_update": "Switched an embed provider",
  "admin/user_api_key_revoke": "Revoked a user's API key",
  "admin/oauth_app_create": "Registered an application",
  "admin/oauth_app_update": "Changed an application",
  "admin/oauth_app_delete": "Deleted an application",
  "admin/oauth_app_secret_rotate": "Replaced an application's client secret",
  "admin/oauth_grant_revoke": "Revoked an app's access to a user",
  "admin/session_revoke": "Revoked a user's session",
  "admin/sessions_revoke_all": "Revoked all sessions of a user",
  "admin/role_create": "Created a role",
  "admin/role_update": "Renamed a role",
  "admin/role_delete": "Deleted a role",
  "admin/group_create": "Created a group",
  "admin/group_rename": "Renamed a group",
  "admin/group_delete": "Deleted a group",
  "admin/group_member_add": "Added a user to a group",
  "admin/group_member_remove": "Removed a user from a group",
  "admin/binding_set": "Granted a role access to a project",
  "admin/binding_delete": "Removed a role's access to a project",
  "admin/project_transfer": "Transferred a project",
  "admin/share_revoke": "Revoked a public link",
  "admin/emoji_create": "Added a custom emoji",
  "admin/emoji_delete": "Deleted a custom emoji",
  "admin/blacklist_rule_create": "Added a blacklist rule",
  "admin/blacklist_rule_update": "Changed a blacklist rule",
  "admin/blacklist_rule_delete": "Deleted a blacklist rule",
  "admin/blacklist_flag_resolve": "Resolved a flagged note",
  "admin/migrate_db": "Database copied from SQLite (command line)",
  "admin/logs_export": "Exported the log",
};

/** An action the log filter offers; value is "category/action". */
export interface LogActionOption {
  value: string;
  category: LogCategory;
  action: string;
  label: string;
}

/**
 * The known actions for the log's Action filter (v6.0.0): those of one area,
 * or of every area (in area order, then by label).
 */
export function logActions(category?: LogCategory): LogActionOption[] {
  const out: LogActionOption[] = [];
  for (const [value, label] of Object.entries(LABELS)) {
    const [cat, action] = value.split("/") as [LogCategory, string];
    if (category && cat !== category) continue;
    if (!LOG_CATEGORIES.includes(cat)) continue;
    out.push({ value, category: cat, action, label });
  }
  return out.sort(
    (a, b) =>
      LOG_CATEGORIES.indexOf(a.category) - LOG_CATEGORIES.indexOf(b.category) ||
      a.label.localeCompare(b.label),
  );
}

/** "Signed in", "Saved a document", ...; unknown actions are de-snake-cased. */
export function logLabel(e: Pick<LogEntry, "category" | "action">): string {
  const known = LABELS[`${e.category}/${e.action}`];
  if (known) return known;
  const s = e.action.replaceAll("_", " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

const str = (v: unknown): string | undefined =>
  typeof v === "string" && v !== "" ? v : typeof v === "number" ? String(v) : undefined;
const list = (v: unknown): string[] | undefined =>
  Array.isArray(v) && v.length > 0 ? v.map((x) => String(x).replaceAll("_", " ")) : undefined;
const plural = (n: number, word: string, many = `${word}s`) => `${n} ${n === 1 ? word : many}`;

/** A one-line summary of the entry's details (names, changes, counts) from its meta. */
export function logDetails(e: Pick<LogEntry, "category" | "action" | "meta">): string {
  const m = e.meta;
  const parts: string[] = [];
  const renamed = (oldKey: string, newKey: string) => {
    const from = str(m[oldKey]);
    const to = str(m[newKey]);
    if (from && to && from !== to) {
      parts.push(`“${from}” → “${to}”`);
      return true;
    }
    return false;
  };

  if (e.category === "admin" && e.action === "logs_export") {
    // 120 rows · auth, login, warn · user #3 · date range
    if (typeof m.rows === "number") parts.push(plural(m.rows, "row"));
    const filters = [str(m.category), str(m.action), str(m.level)].filter((x): x is string => !!x);
    if (filters.length > 0) parts.push(filters.join(", ").replaceAll("_", " "));
    if (str(m.user_id)) parts.push(`user #${str(m.user_id)}`);
    if (m.from !== undefined || m.to !== undefined) parts.push("date range");
    if (typeof m.error === "string") parts.push(m.error);
    return parts.join(" · ");
  }

  if (e.category === "admin" && e.action === "embed_update") {
    // YouTube · turned on · reset to .env
    if (str(m.provider)) parts.push(str(m.provider) ?? "");
    parts.push(m.enabled === true ? "turned on" : "turned off");
    if (m.reset === true) parts.push("reset to .env");
    return parts.join(" · ");
  }
  if (e.action.startsWith("webhook_")) return webhookDetails(m, renamed, parts);

  const isCollection = e.category === "project" && e.action.startsWith("collection_");
  // Project and collection names; older entries and some actions carry only ids.
  const projectName = str(m.project_name) ?? str(m.project);
  const collectionName = str(m.collection_name) ?? str(m.collection);

  if (!renamed("old_title", "title") && str(m.title)) parts.push(`“${str(m.title)}”`);
  if (e.category === "project" && e.action === "folder_move") {
    // "Project / Collection / a/b" → "Project / Collection / c/b", 3 documents.
    const at = (p: unknown, c: unknown, f: unknown) =>
      [str(p), str(c), str(f)].filter((x): x is string => !!x).join(" / ");
    const from = at(m.project, m.collection, m.folder);
    const to = at(m.to_project, m.to_collection, m.new_folder);
    if (from && to) parts.push(`“${from}” → “${to}”`);
    if (typeof m.moved === "number") parts.push(plural(m.moved, "document"));
    return parts.join(" · ");
  }
  if (
    e.category === "project" &&
    (e.action === "permission_set" || e.action === "permission_delete")
  ) {
    // role “editors” · view → write · in "Project / Collection". Entries
    // before v5.1.0 have no subject: they are roles.
    const subject = str(m.subject) ?? "role";
    const name =
      subject === "user"
        ? (str(m.username) ?? str(m.user) ?? str(m.name))
        : subject === "group"
          ? (str(m.group) ?? str(m.group_name) ?? str(m.name))
          : (str(m.role) ?? str(m.name));
    if (name) parts.push(subject === "user" ? `user @${name}` : `${subject} “${name}”`);
    const from = str(m.old_access);
    const to = str(m.access);
    if (from && to) parts.push(`${from} → ${to}`);
    else if (to) parts.push(to);
    else if (from) parts.push(`was ${from}`);
    const where = [projectName, collectionName].filter((x): x is string => !!x).join(" / ");
    if (where) parts.push(`in “${where}”`);
    return parts.join(" · ");
  }
  if (isCollection) {
    // name/old_name are the collection's; say which project it is in.
    if (!renamed("old_name", "name") && (str(m.name) ?? collectionName))
      parts.push(`“${str(m.name) ?? collectionName}”`);
    if (e.action === "collection_move") {
      const from = str(m.from_project_name) ?? str(m.from_project);
      if (from && projectName) parts.push(`“${from}” → “${projectName}”`);
      else if (projectName) parts.push(`to “${projectName}”`);
    } else if (projectName) {
      parts.push(`in “${projectName}”`);
    }
  } else {
    if (!renamed("old_name", "name") && str(m.name)) {
      // A folder rename names the project and the collection the folder is in.
      parts.push(
        collectionName && e.action === "folder_rename"
          ? `“${str(m.name)} / ${collectionName}”`
          : `“${str(m.name)}”`,
      );
    }
  }
  renamed("old_folder", "folder");
  if (!renamed("old_username", "new_username") && str(m.username))
    parts.push(`@${str(m.username)}`);
  const changed = list(m.changed) ?? (e.action === "username_change" ? undefined : list(m.fields));
  if (changed) parts.push(changed.join(", "));
  const roles = list(m.roles);
  if (roles) parts.push(`roles: ${roles.join(", ")}`);
  if (typeof m.reason === "string") parts.push(m.reason.replaceAll("_", " "));
  if (
    !isCollection &&
    (typeof m.from_folder === "string" ||
      typeof m.from_project_id === "number" ||
      "from_collection_id" in m)
  )
    parts.push("moved");
  if (m.autosave === true) parts.push("autosave");
  if (e.action === "lock_takeover" && str(m.from)) parts.push(`from @${str(m.from)}`);
  if (typeof m.count === "number") parts.push(plural(m.count, "session"));
  if (typeof m.documents_created === "number") {
    parts.push(`${plural(m.documents_created, "document")} created`);
    if (typeof m.collections_created === "number" && m.collections_created > 0) {
      parts.push(`${plural(m.collections_created, "collection")} created`);
    }
    if (typeof m.documents_updated === "number" && m.documents_updated > 0) {
      parts.push(`${m.documents_updated} updated`);
    }
    if (typeof m.attachments_created === "number" && m.attachments_created > 0) {
      parts.push(plural(m.attachments_created, "attachment"));
    }
    if (typeof m.failed === "number" && m.failed > 0) parts.push(`${m.failed} failed`);
  }
  if (typeof m.documents === "number") {
    parts.push(plural(m.documents, "document"));
    if (typeof m.attachments === "number") parts.push(plural(m.attachments, "attachment"));
  }
  if (typeof m.projects_transferred === "number" && m.projects_transferred > 0) {
    parts.push(`${plural(m.projects_transferred, "project", "projects")} transferred`);
  }
  if (typeof m.can_write === "boolean") {
    parts.push(
      m.can_write
        ? "read & write"
        : m.can_read !== false
          ? "read only"
          : m.can_view === true
            ? "view only"
            : "no access",
    );
  }
  if (typeof m.size_bytes === "number") parts.push(formatBytes(m.size_bytes));
  if (typeof m.error === "string") parts.push(m.error);
  // The key itself, or the key a request was made with.
  if (str(m.prefix)) parts.push(`key bdk_${str(m.prefix)}…`);
  if (m.via === "api_key" && str(m.via_key)) parts.push(`with API key bdk_${str(m.via_key)}…`);
  // OAuth apps: the app an entry is about, or the one that made the request.
  if (str(m.app)) parts.push(`app “${str(m.app)}”`);
  if (e.action === "oauth_app_update" && typeof m.enabled === "boolean") {
    parts.push(m.enabled ? "turned on" : "turned off");
  }
  if (m.via === "oauth" && str(m.via_key)) parts.push(`with app “${str(m.via_key)}”`);
  return parts.join(" · ");
}

/** “CI” · hooks.example.com · url, enabled · switched off. */
function webhookDetails(
  m: LogEntry["meta"],
  renamed: (oldKey: string, newKey: string) => boolean,
  parts: string[],
): string {
  if (!renamed("old_name", "name") && str(m.name)) parts.push(`“${str(m.name)}”`);
  if (str(m.host))
    parts.push(str(m.old_host) ? `${str(m.old_host)} → ${str(m.host)}` : `${str(m.host)}`);
  // "name", "enabled" and the host are told by their new values.
  const changed = (str(m.changed) ?? "")
    .split(", ")
    .filter((f) => f !== "" && f !== "name" && f !== "enabled");
  if (changed.length > 0) parts.push(`changed ${changed.join(", ").replaceAll("_", " ")}`);
  if (typeof m.enabled === "boolean") parts.push(m.enabled ? "switched on" : "switched off");
  if (str(m.project)) parts.push(`only “${str(m.project)}”`);
  if (typeof m.ok === "boolean") parts.push(m.ok ? "delivered" : "failed");
  if (str(m.status_code)) parts.push(`HTTP ${str(m.status_code)}`);
  if (str(m.event)) parts.push(`${str(m.event)}`);
  if (m.reason === "failures") parts.push("too many failed deliveries in a row");
  if (m.reason === "gone") parts.push("the receiver answered 410 Gone");
  return parts.join(" · ");
}

/** 1536 → "1.5 KB". */
export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}
