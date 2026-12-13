// API types shared with the Go backend. Keep in sync with the Go response
// structs (backend/internal/httpapi).

/** Error codes from backend/internal/httpapi/json.go. */
export type ErrorCode =
  | "bad_request"
  | "unauthorized"
  | "forbidden"
  | "not_found"
  | "method_not_allowed"
  | "conflict"
  | "too_many_requests"
  | "internal"
  | "invalid_credentials"
  | "account_disabled"
  | "precondition_required"
  | "project_name_taken"
  | "project_not_empty"
  | "folder_taken"
  | "invalid_location"
  | "invalid_type"
  | "collection_name_taken"
  | "collection_not_empty"
  | "version_conflict"
  | "too_large"
  | "unsupported_type"
  | "username_taken"
  | "role_name_taken"
  | "builtin_role"
  | "last_admin"
  | "wrong_password"
  | "share_exists"
  | "view_only"
  | "document_locked"
  | "template_name_taken"
  | "invalid_name"
  | "emoji_name_taken"
  | "invalid_icon"
  | "invalid_color"
  | "role_not_bound";

/** Client-side codes for failures that never reached a JSON error body. */
export type ClientErrorCode = "network_error" | "http_error" | "invalid_response";

/** JSON error envelope: {"error":{"code":"...","message":"..."}}. */
export interface ErrorBody {
  error: {
    code: ErrorCode;
    message: string;
  };
}

/** GET /healthz */
export interface HealthResponse {
  status: "ok";
}

/** GET /api/v1/me and the POST /api/v1/auth/login response (Go: httpapi.UserResponse). */
export interface User {
  id: number;
  username: string;
  email: string;
  display_name: string;
  roles: string[];
  is_admin: boolean;
  /** Uploaded avatar (versioned URL, cacheable); null = generated initials avatar. */
  avatar_url: string | null;
}

/** GET /api/v1/auth/session (Go: httpapi.AuthSessionResponse): the session probe. */
export interface AuthSessionResponse {
  /** null when logged out. */
  user: User | null;
}

/** PATCH /api/v1/me body (Go: httpapi.ProfilePatch). Absent fields are kept. */
export interface ProfilePatch {
  username?: string;
  email?: string;
  /** "" falls back to the username. */
  display_name?: string;
}

/** PUT /api/v1/me/password body (Go: httpapi.PasswordChangeRequest). */
export interface PasswordChangeRequest {
  current_password: string;
  new_password: string;
}

export type Theme = "light" | "dark" | "system";

export type TocPosition = "right" | "left" | "off";

/** Colour theme (palette); light/dark stays `theme`. Go: config.ColorThemes. */
export type ColorTheme = "neutral" | "slate" | "ocean" | "forest" | "rose" | "amber" | "violet";

/**
 * What `/` opens (v4.0.0): "home" | "last" | "search" | "recent" |
 * `project:<id>` | `document:<id>`.
 */
export type StartView = string;

/** Delivery of one notification kind; digest and email come later ("Soon" in the UI). */
export type NotifyMode = "in_app" | "off";

/** GET /api/v1/me/preferences: effective preferences, user values over server defaults (Go: prefs.Preferences). */
export interface Preferences {
  theme: Theme;
  /** "DD.MM.YYYY" | "YYYY-MM-DD" | "MM/DD/YYYY" */
  date_format: string;
  time_format: "24h" | "12h";
  first_day_of_week: "monday" | "sunday";
  autosave: boolean;
  /** px, 10–32 */
  note_text_size: number;
  syntax_theme: string;
  /** Record my note views and show me who read notes I can write; off = opt out of both. */
  viewer_insights: boolean;
  /** Notifications still arrive in the panel, but the bell shows no badge. */
  silent_notifications: boolean;
  /** Where a note's table of contents sits (read view); "off" hides it. */
  toc_position: TocPosition;
  /**
   * Keyboard shortcut overrides: action id → combo ("" = disabled), see
   * lib/shortcuts.ts. Only the changed ones; a PATCH replaces the whole map.
   */
  shortcuts: Record<string, string>;
  /** Effective colour theme (user override, else workspace default). */
  color_theme: ColorTheme;
  /** "#rrggbb"; "" = the palette's own. PATCH "" resets to the workspace default. */
  accent_color: string;
  /** "#rrggbb"; "" = the palette's own. PATCH "" resets to the workspace default. */
  accent_text_color: string;
  /** PATCH "" resets to the workspace default. */
  start_view: StartView;
  notify_mention: NotifyMode;
  notify_change: NotifyMode;
  /** Effective name (the user's, else the workspace's), ≤ 64 runes. PATCH "" resets. */
  brand_name: string;
  /** Effective description, ≤ 280 runes, shown on Home. PATCH "" resets. */
  brand_description: string;
  /** The user's logo, else the workspace logo, else null (built-in). Carries ?v=. Read-only. */
  brand_logo_url: string | null;
}

/** GET /api/v1/branding (no session): what the login and public share pages show. */
export interface Branding {
  name: string;
  description: string;
  /** null = the built-in logo. Carries ?v=. */
  logo_url: string | null;
  color_theme: ColorTheme;
  accent_color: string;
  accent_text_color: string;
}

/** Effective workspace settings (GET /config `workspace`, PATCH /admin/workspace answer). */
export interface WorkspaceSettings extends Branding {
  toc_position: TocPosition;
  start_view: StartView;
}

/** PATCH /api/v1/admin/workspace body; "" deletes the key (back to the config default). */
export type WorkspacePatch = Partial<
  Omit<WorkspaceSettings, "logo_url" | "color_theme" | "toc_position">
> & { color_theme?: ColorTheme | ""; toc_position?: TocPosition | "" };

/** GET /api/v1/documents/recent row: a search hit without snippet. */
export interface RecentDocument extends Omit<SearchHit, "snippet"> {
  /** null = deleted user. */
  updated_by: UserRef | null;
}

/**
 * PATCH /api/v1/me/preferences body (Go: prefs.Patch). Absent fields are kept;
 * "" for color_theme, accent_color, accent_text_color or start_view resets to
 * the workspace default.
 */
export type PreferencesPatch = Partial<Omit<Preferences, "color_theme" | "brand_logo_url">> & {
  color_theme?: ColorTheme | "";
};

/** POST /api/v1/auth/login body (Go: httpapi.LoginRequest). */
export interface LoginRequest {
  username: string;
  password: string;
}

/** A user reference embedded in other resources; null = deleted user / unknown. */
export interface UserRef {
  id: number;
  username: string;
}

/** Cursor-paginated list envelope. */
export interface Page<T> {
  items: T[];
  next_cursor: string | null;
}

/** One reader of a note (Go: httpapi.Viewer). Timestamps are unix ms. */
export interface Viewer {
  user: UserRef;
  first_viewed_at: number;
  last_viewed_at: number;
  view_count: number;
  /** Has the note's read view open right now. */
  online: boolean;
}

/** PUT /api/v1/documents/{id}/presence (Go: httpapi.PresenceResponse). */
export interface PresenceResponse {
  /** Other users with the note open now; empty unless I may see its insights. */
  online: UserRef[];
}

/** GET /api/v1/documents/{id}/views (Go: httpapi.ViewerInsights): totals + a page of viewers. */
export interface ViewerInsights extends Page<Viewer> {
  /** Distinct readers (only those who share their views). */
  viewers: number;
  /** Counted views (reopening within 30 min counts once). */
  views: number;
}

/** GET /api/v1/projects item (Go: httpapi.ProjectResponse). */
export interface Project {
  id: number;
  name: string;
  slug: string;
  owner_id: number;
  owner_username: string;
  /** The current user owns it. */
  owned: boolean;
  /** Visible through a role, not owned. */
  shared: boolean;
  /** Can read document content at the project root; false = view-only there. */
  can_read: boolean;
  /** Can create/edit documents at the project root (and manage collections). */
  can_write: boolean;
  /** Can read at the root or in at least one collection (collection overrides). */
  can_read_any: boolean;
  /** Can write at the root or in at least one collection (collection overrides). */
  can_write_any: boolean;
  /** Can rename/delete it and manage its permissions and appearance (owner or admin). */
  can_manage: boolean;
  /** Non-archived documents. */
  document_count: number;
  /** Lucide icon name ("" = default). */
  icon: string;
  /** Palette color name ("" = default), see LocationColor. */
  color: string;
}

/** POST /api/v1/collections/{id}/folders/rename response (Go: httpapi.RenameFolderResponse). */
export interface RenameFolderResponse {
  /** The folder's new path inside the collection, e.g. "api/v3". */
  folder: string;
}

/** POST /api/v1/collections/{id}/folders/move response (Go: httpapi.MoveFolderResponse). */
export interface MoveFolderResponse {
  /** The folder's new path inside the target collection, e.g. "guides/api". */
  folder: string;
  collection_id: number;
  project_id: number;
  /** Active notes moved (the folder and everything below it). */
  moved: number;
}

/** A collection inside a project (Go: gen.Collection; v2.0.0 hierarchy). Timestamps: unix ms. */
export interface Collection {
  id: number;
  project_id: number;
  name: string;
  /** Directory under notes/<project>/, unique per project. */
  slug: string;
  /** "" = default. */
  icon: string;
  /** "" = default. */
  color: string;
  /** The caller can read content in it (effective: project binding or a collection override). */
  can_read: boolean;
  /** The caller can create/edit notes in it (effective). */
  can_write: boolean;
  /** Display order inside the project. */
  position: number;
  created_at: number;
  updated_at: number;
}

/**
 * Where a document lives: the project root (collection_id null, folder ""),
 * a collection root (folder "") or a folder inside a collection.
 */
export interface DocumentLocation {
  project_id: number;
  /** null = the project root. */
  collection_id: number | null;
  /** Slug path inside the collection ("" = its root); a folder needs a collection. */
  folder: string;
}

/** GET /api/v1/projects/{id}/documents item (Go: httpapi.DocumentSummary). Timestamps: unix ms. */
/**
 * Who holds a document's edit lock (Go: httpapi.LockInfo). Timestamps are
 * unix ms. GET/PUT /documents/{id}/lock answer {lock: LockInfo | null}; a 423
 * document_locked error body carries the holder's lock.
 */
export interface LockInfo {
  user: UserRef;
  since: number;
  expires_at: number;
}

/** What kind of note a document is (Go: notes.DocType); "documentation" is the default. */
export type DocType = "documentation" | "install" | "diagram";

export interface DocumentSummary {
  id: number;
  type: DocType;
  project_id: number;
  /** null = the project root. */
  collection_id: number | null;
  /** Folder inside the collection as a slug path ("" = its root), e.g. "api/v2". */
  folder: string;
  /** Directory relative to the project: [<collection-slug>/][<folder>], e.g. "guide/api/v2". */
  dir: string;
  title: string;
  slug: string;
  version: number;
  updated_at: number;
  updated_by: UserRef | null;
  /** Who holds the edit lock (project document lists only; absent when nobody is editing). */
  editing?: UserRef;
  /** The caller can edit the note (effective access at its location). */
  can_write: boolean;
}

/** GET /api/v1/documents/{id} (Go: httpapi.DocumentResponse). */
export interface Document extends DocumentSummary {
  content: string;
  created_at: number;
  created_by: UserRef | null;
  /** The file is missing on disk (found by startup reconcile); content is "". */
  missing: boolean;
  /** The caller can read the note's content (effective access at its location). */
  can_read?: boolean;
}

/** POST /api/v1/documents body. */
export interface CreateDocumentRequest {
  project_id: number;
  /** Omitted/null: the project root. */
  collection_id?: number | null;
  /** Inside the collection; free text, slugified per segment by the server ("API docs/v2" → "api-docs/v2"); "" = root. */
  folder?: string;
  title: string;
  content: string;
  /** Omitted: "documentation". */
  type?: DocType;
  /**
   * The template the content was made from (/new?template=): its relative
   * links are written from the template's file and get rebased for the note;
   * linked attachments of another project are copied along.
   */
  template_id?: number;
}

/** PUT /api/v1/documents/{id} body (sent with If-Match: <version>). */
export interface UpdateDocumentRequest {
  title: string;
  project_id: number;
  /** Omitted: keep the current collection (when the project stays); null = the project root. */
  collection_id?: number | null;
  /** Omitted: keep the current folder (when the collection stays). "" = the collection root. */
  folder?: string;
  content: string;
  /** Omitted: keep the current type; a type-only change is a real save. */
  type?: DocType;
}

/** Body of POST /documents/{id}/move (Go: httpapi.MoveDocumentRequest); If-Match carries the version. */
export interface MoveDocumentRequest {
  project_id: number;
  /** Omitted: keep the current collection (when the project stays); null = the project root. */
  collection_id?: number | null;
  /** Target folder inside the collection; "" = its root. */
  folder: string;
}

/**
 * 403 view_only body of GET /documents/{id} (Go: httpapi.ViewOnlyBody): the user
 * sees the project (view-only role) but not the content; only the summary comes back.
 */
export interface ViewOnlyBody extends ErrorBody {
  document: DocumentSummary;
}

/** 409 version_conflict body: the error envelope plus the server's current document. */
export interface VersionConflictBody extends ErrorBody {
  current: Document;
}

/** GET /api/v1/documents/{id}/versions item, newest first (Go: httpapi.VersionSummary). */
export interface VersionSummary {
  id: number;
  document_id: number;
  /** The document version at snapshot time. */
  version: number;
  title: string;
  size_bytes: number;
  created_at: number;
  created_by: UserRef | null;
}

/** GET /api/v1/documents/{id}/versions/{vid} (Go: httpapi.VersionResponse). */
export interface Version extends VersionSummary {
  content: string;
}

/** POST /api/v1/projects/{id}/attachments response (Go: httpapi.AttachmentResponse). */
export interface Attachment {
  id: number;
  project_id: number;
  document_id: number | null;
  /** Original file name. */
  name: string;
  stored_name: string;
  mime_type: string;
  size_bytes: number;
  created_at: number;
  /** Relative to the project directory: "_attachments/<stored_name>". */
  path: string;
  /** Serves the file through the API (session + permission check). */
  url: string;
}

/** GET /api/v1/attachments item (Go: httpapi.AttachmentListItem). */
export interface AttachmentListItem extends Attachment {
  project_name: string;
  /** The document it was uploaded from, while still in the same project. */
  document: { id: number; title: string; archived: boolean } | null;
  /** null = deleted user. */
  uploaded_by: UserRef | null;
  /** Write access to the project. */
  can_delete: boolean;
}

/** GET /api/v1/archive item (Go: httpapi.ArchivedDocumentResponse). */
export interface ArchivedDocument {
  id: number;
  type: DocType;
  project_id: number;
  project_name: string;
  /** null = the project root; collection_name is "" then. */
  collection_id: number | null;
  collection_name: string;
  /** Inside the collection. */
  folder: string;
  /** Relative to the project: [<collection-slug>/][<folder>]. */
  dir: string;
  title: string;
  slug: string;
  archived_at: number;
  /** null = deleted user. */
  archived_by: UserRef | null;
  /** May restore and permanently delete it. */
  can_write: boolean;
}

/** GET /api/v1/about (Go: httpapi.AboutResponse). */
export interface About {
  version: string;
  /** RFC 3339 UTC, or "unknown" for dev builds. */
  build_date: string;
  go_version: string;
  os: string;
  arch: string;
}

/** A piece of a search excerpt; `match` marks the query hits (Go: notes.SnippetPart). */
export interface SnippetPart {
  text: string;
  match: boolean;
}

/** GET /api/v1/search item (Go: httpapi.SearchHit). */
export interface SearchHit {
  id: number;
  type: DocType;
  project_id: number;
  project_name: string;
  /** null = the project root; collection_name is "" then. */
  collection_id: number | null;
  collection_name: string;
  /** Inside the collection. */
  folder: string;
  /** Relative to the project: [<collection-slug>/][<folder>]. */
  dir: string;
  slug: string;
  title: string;
  updated_at: number;
  snippet: SnippetPart[];
}

/** A public read-only link (Go: httpapi.ShareResponse). */
export interface Share {
  id: number;
  document_id: number;
  /** 32 random bytes, base64url. */
  token: string;
  /** BEDOCU_BASE_URL + "/s/" + token. */
  url: string;
  created_at: number;
  /** null = never. */
  expires_at: number | null;
  /** null = deleted user. */
  created_by: UserRef | null;
}

/** GET /api/v1/admin/shares item (Go: httpapi.AdminShareResponse). */
export interface AdminShare extends Share {
  document_title: string;
  project_id: number;
  project_name: string;
}

/** Expiry choices of a public link, in days (0 = never). */
export type ShareExpiryDays = 0 | 1 | 7 | 30;

/** GET /api/v1/public/shares/{token}: what a public link shows (Go: httpapi.PublicDocumentResponse). */
export interface PublicDocument {
  title: string;
  type: DocType;
  /** Markdown. */
  content: string;
  /** Directory relative to the project, to resolve relative attachment links. */
  dir: string;
  updated_at: number;
  expires_at: number | null;
  /** Custom emojis the note uses: name → image URL. */
  emojis?: Record<string, string>;
}

/** GET /api/v1/config: server settings the SPA needs (Go: httpapi.ClientConfig). */
export interface ClientConfig {
  /** BEDOCU_BASE_URL without a trailing slash. */
  base_url: string;
  public_sharing: boolean;
  max_upload_mb: number;
  allowed_upload_types: string[];
  max_document_mb: number;
  autosave_debounce_ms: number;
  max_avatar_kb: number;
  /** Size limit of a backup zip upload (Settings → Import backup). */
  max_import_mb: number;
  password_min_length: number;
  /** Archived documents are deleted for good this many days after archiving; 0 = kept forever. */
  archive_retention_days: number;
  /** Size limit of a custom emoji upload (Admin → Emojis). */
  max_emoji_kb: number;
  /** Size limit of a workspace logo upload (admins). */
  max_logo_kb: number;
  /** Effective workspace settings (v4.0.0). */
  workspace: WorkspaceSettings;
}

/** What a backup import does with a note that already exists at the same path. */
export type ImportConflict = "skip" | "overwrite" | "copy";

/** POST /api/v1/me/backup/import result (Go: httpapi.ImportResponse). */
export interface ImportResult {
  projects_created: number;
  projects_matched: number;
  collections_created: number;
  documents_created: number;
  documents_updated: number;
  documents_unchanged: number;
  documents_skipped: number;
  attachments_created: number;
  attachments_skipped: number;
  templates_created: number;
  /** Files not imported; issues lists at most the first 200. */
  failed: number;
  issues: { path: string; reason: string }[];
}

/** GET /api/v1/me/sessions and /admin/users/{id}/sessions item (Go: httpapi.SessionResponse). */
export interface Session {
  id: number;
  os: string;
  browser: string;
  ip: string;
  /** "" = unknown (no GeoIP). */
  location: string;
  user_agent: string;
  created_at: number;
  last_seen_at: number;
  expires_at: number;
  /** The session making this request. */
  current: boolean;
}

// ---------------------------------------------------------------- audit log (Phase 7)

/** Audit log levels (Go: audit.Levels). */
export const LOG_LEVELS = ["info", "warn", "error"] as const;
export type LogLevel = (typeof LOG_LEVELS)[number];

/** Audit log areas (Go: audit.Categories). */
export const LOG_CATEGORIES = [
  "auth",
  "document",
  "project",
  "settings",
  "admin",
  "attachment",
  "session",
] as const;
export type LogCategory = (typeof LOG_CATEGORIES)[number];

/** GET /api/v1/me/logs and /admin/logs item (Go: httpapi.LogEntryResponse). */
export interface LogEntry {
  id: number;
  /** Who did it; null = anonymous, system or deleted user. */
  user: UserRef | null;
  created_at: number;
  level: LogLevel;
  category: LogCategory;
  /** snake_case, e.g. "login_failed". */
  action: string;
  target_type: string;
  target_id: string;
  ip: string;
  meta: Record<string, unknown>;
}

/** Filters of the log list; every field is optional. */
export interface LogFilter {
  /** Unix ms, inclusive. */
  from?: number;
  /** Unix ms, inclusive. */
  to?: number;
  level?: LogLevel;
  category?: LogCategory;
  /** Admin view only: one user. */
  user_id?: number;
}

// ---------------------------------------------------------------- admin (Phase 6)

/** A role assigned to a user (Go: httpapi.RoleRefResponse). */
export interface RoleRef {
  id: number;
  name: string;
}

/** GET /api/v1/admin/users item (Go: httpapi.AdminUserResponse). Timestamps: unix ms. */
export interface AdminUser {
  id: number;
  username: string;
  email: string;
  display_name: string;
  roles: RoleRef[];
  is_admin: boolean;
  disabled: boolean;
  disabled_at: number | null;
  created_at: number;
  /** null = no live session. */
  last_seen_at: number | null;
  session_count: number;
  /** Owned projects. */
  project_count: number;
}

/** POST /api/v1/admin/users body (Go: httpapi.AdminCreateUserRequest). */
export interface AdminCreateUserRequest {
  username: string;
  email: string;
  display_name: string;
  /** Temporary password, handed to the user out of band. */
  password: string;
  /** Empty: the built-in "user" role. */
  role_ids: number[];
}

/** DELETE /api/v1/admin/users/{id} response. */
/** Instance-wide counts for the admin dashboard (Go: httpapi.AdminStatsResponse). */
export interface AdminStats {
  users: number;
  users_disabled: number;
  roles: number;
  projects: number;
  collections: number;
  /** Implicit folders holding active notes (parents of nested ones included). */
  folders: number;
  /** Active (not archived) documents. */
  documents: number;
  /** Live public links. */
  shares: number;
  attachments: number;
  /** Archived documents. */
  archived: number;
}

export interface AdminDeleteUserResult {
  projects_transferred: number;
  /** 0 when nothing was transferred. */
  new_owner_id: number;
}

/** A role ↔ project grant (Go: httpapi.BindingResponse). */
export interface RoleBinding {
  project_id: number;
  project_name: string;
  owner_username: string;
  /** Always true: the binding itself grants view (titles, no content). */
  can_view: boolean;
  can_read: boolean;
  can_write: boolean;
}

/** Access level of a role at a project or collection (view < read < write). */
export type AccessLevel = "view" | "read" | "write";

/** A role's access on a project, or its override on a collection (Go: httpapi.PermissionBinding). */
export interface PermissionBinding {
  role_id: number;
  role_name: string;
  access: AccessLevel;
}

/** A role that may be bound (Go: httpapi.PermissionRole). */
export interface PermissionRole {
  id: number;
  name: string;
}

/** GET/PUT/DELETE /api/v1/projects/{id}/permissions[/{role_id}]. */
export interface ProjectPermissions {
  /** Sorted by role name. */
  bindings: PermissionBinding[];
  /** Roles that may be bound, sorted by name. */
  roles: PermissionRole[];
}

/** GET/PUT/DELETE /api/v1/collections/{id}/permissions[/{role_id}]. */
export interface CollectionPermissions {
  /** The project's bindings. */
  inherited: PermissionBinding[];
  /** Overrides on this collection (only for roles bound to the project). */
  overrides: PermissionBinding[];
  /** Roles bound to the project: the ones an override can target. */
  roles: PermissionRole[];
}

/** GET /api/v1/admin/roles item (Go: httpapi.RoleResponse). */
export interface Role {
  id: number;
  name: string;
  description: string;
  /** admin / user: can't be renamed or deleted. */
  builtin: boolean;
  created_at: number;
  user_count: number;
  bindings: RoleBinding[];
}

/** A note that links to another one (Go: httpapi.Backlink). */
export interface Backlink {
  id: number;
  type: DocType;
  project_id: number;
  /** null = the project root; collection_name is "" then. */
  collection_id: number | null;
  collection_name: string;
  /** Inside the collection. */
  folder: string;
  /** Relative to the project: [<collection-slug>/][<folder>]. */
  dir: string;
  slug: string;
  title: string;
  updated_at: number;
}

/** A user who can read a project: @mention candidates (Go: httpapi.ProjectMember). */
export interface ProjectMember {
  id: number;
  username: string;
  display_name: string;
}

/** One notification (Go: httpapi.Notification). Timestamps are unix ms. */
export interface Notification {
  id: number;
  /** mention: I was @mentioned; change: a note I follow was edited. */
  kind: "mention" | "change";
  /** Who caused it; null = deleted user. */
  actor: UserRef | null;
  document: { id: number; title: string };
  created_at: number;
  read_at: number | null;
}

/** GET|PUT|DELETE /api/v1/documents/{id}/subscription (Go: httpapi.SubscriptionResponse). */
export interface SubscriptionResponse {
  subscribed: boolean;
}

/** GET /api/v1/me/notifications/unread (Go: httpapi.UnreadResponse). */
export interface NotificationCounts {
  unread: number;
  /** Unread ones that arrived since the panel was last opened: the bell's badge. */
  unseen: number;
}

/** GET /api/v1/me/notifications (Go: httpapi.NotificationPage). */
export interface NotificationPage extends Page<Notification>, NotificationCounts {}

/** GET /api/v1/templates item (Go: httpapi.TemplateResponse). project_id null = workspace template. */
export interface Template {
  id: number;
  project_id: number | null;
  /** "" for a workspace template. */
  project_name: string;
  name: string;
  slug: string;
  type: DocType;
  created_by: UserRef | null;
  updated_by: UserRef | null;
  created_at: number;
  updated_at: number;
  /** Edit, rename, delete: admins (workspace) or write access to the project. */
  can_manage: boolean;
  /** Markdown body; only on GET one, create and update. */
  content?: string;
}

/** POST /api/v1/templates body. */
export interface CreateTemplateRequest {
  /** null/absent = workspace template (admins only). */
  project_id?: number | null;
  name: string;
  type?: DocType;
  content: string;
  /** Collection of the source note (Templatize); the server checks write there too. */
  collection_id?: number | null;
}

/** PATCH /api/v1/templates/{id} body; absent fields are kept. */
export interface UpdateTemplateRequest {
  name?: string;
  type?: DocType;
  content?: string;
  /**
   * Moves the template: null = workspace (admins), a number = that project
   * (write access). Omitted keeps the scope. Linked attachments are copied
   * into the target project.
   */
  project_id?: number | null;
}

/** GET /api/v1/emojis item (Go: httpapi.EmojiResponse). */
export interface CustomEmoji {
  id: number;
  name: string;
  /** /api/v1/emojis/<name>?v=... */
  url: string;
  created_at: number;
  created_by: number | null;
}
