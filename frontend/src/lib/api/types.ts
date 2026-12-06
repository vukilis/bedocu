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
  | "category_name_taken"
  | "category_not_empty"
  | "version_conflict"
  | "too_large"
  | "unsupported_type"
  | "username_taken"
  | "role_name_taken"
  | "builtin_role"
  | "last_admin";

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
}

export type Theme = "light" | "dark" | "system";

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
}

/** PATCH /api/v1/me/preferences body (Go: httpapi.PreferencesPatch). Only theme for now (Phase 7 adds the rest). */
export interface PreferencesPatch {
  theme?: Theme;
}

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

/** GET /api/v1/categories item (Go: httpapi.CategoryResponse). */
export interface Category {
  id: number;
  name: string;
  slug: string;
  owner_id: number;
  owner_username: string;
  /** The current user owns it. */
  owned: boolean;
  /** Visible through a role, not owned. */
  shared: boolean;
  /** Can create/edit documents in it. */
  can_write: boolean;
  /** Can rename/delete it (owner or admin). */
  can_manage: boolean;
  /** Non-archived documents. */
  document_count: number;
}

/** GET /api/v1/categories/{id}/documents item (Go: httpapi.DocumentSummary). Timestamps: unix ms. */
export interface DocumentSummary {
  id: number;
  category_id: number;
  /** Folder inside the category as a slug path ("" = category root), e.g. "api/v2". */
  folder: string;
  title: string;
  slug: string;
  version: number;
  updated_at: number;
  updated_by: UserRef | null;
}

/** GET /api/v1/documents/{id} (Go: httpapi.DocumentResponse). */
export interface Document extends DocumentSummary {
  content: string;
  created_at: number;
  created_by: UserRef | null;
  /** The file is missing on disk (found by startup reconcile); content is "". */
  missing: boolean;
}

/** POST /api/v1/documents body. */
export interface CreateDocumentRequest {
  category_id: number;
  /** Free text, slugified per segment by the server ("API docs/v2" → "api-docs/v2"); "" = root. */
  folder?: string;
  title: string;
  content: string;
}

/** PUT /api/v1/documents/{id} body (sent with If-Match: <version>). */
export interface UpdateDocumentRequest {
  title: string;
  category_id: number;
  /** Omitted: keep the current folder. "" moves the note to the category root. */
  folder?: string;
  content: string;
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

/** POST /api/v1/categories/{id}/attachments response (Go: httpapi.AttachmentResponse). */
export interface Attachment {
  id: number;
  category_id: number;
  document_id: number | null;
  /** Original file name. */
  name: string;
  stored_name: string;
  mime_type: string;
  size_bytes: number;
  created_at: number;
  /** Relative to the category directory: "_attachments/<stored_name>". */
  path: string;
  /** Serves the file through the API (session + permission check). */
  url: string;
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
  /** Owned categories. */
  category_count: number;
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
export interface AdminDeleteUserResult {
  categories_transferred: number;
  /** 0 when nothing was transferred. */
  new_owner_id: number;
}

/** GET /api/v1/admin/users/{id}/sessions item (Go: httpapi.AdminSessionResponse). */
export interface AdminSession {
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

/** A role ↔ category grant (Go: httpapi.BindingResponse). */
export interface RoleBinding {
  category_id: number;
  category_name: string;
  owner_username: string;
  can_read: boolean;
  can_write: boolean;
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
