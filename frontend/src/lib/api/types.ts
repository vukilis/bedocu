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
  | "method_disabled"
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
  | "presentation_active"
  | "template_name_taken"
  | "invalid_name"
  | "invalid_passkey"
  | "passkey_taken"
  | "emoji_name_taken"
  | "invalid_icon"
  | "invalid_color"
  | "role_not_bound"
  | "invalid_code"
  | "mail_unavailable"
  | "email_missing"
  | "email_verified"
  | "email_taken"
  | "signup_disabled"
  | "last_sign_in_method"
  | "invalid_provider"
  | "provider_name_taken"
  | "secret_key_missing"
  | "discovery_failed"
  | "content_blocked"
  | "signup_blocked"
  | "invalid_pattern"
  | "totp_enabled"
  | "totp_not_set_up"
  | "mfa_expired"
  | "group_name_taken"
  | "subject_not_bound"
  | "password_change_required"
  | "no_email"
  | "mail_failed"
  | "invalid_token"
  | "insufficient_scope"
  | "session_required"
  | "invalid_scope"
  | "api_key_limit"
  // OAuth provider (v9.0.0).
  | "invalid_oauth_request"
  | "consent_required"
  // Webhooks (v9.0.0).
  | "webhook_limit"
  | "webhook_disabled";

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
  /** The email was proven (set by an admin or confirmed with a code). */
  email_verified: boolean;
  display_name: string;
  roles: string[];
  is_admin: boolean;
  /** Uploaded avatar (versioned URL, cacheable); null = generated initials avatar. */
  avatar_url: string | null;
  /** The account has a password (false for accounts made by email code or SSO sign-up). */
  has_password: boolean;
  /**
   * An admin asked for a new password (v6.0.0): until PUT /me/password
   * succeeds every other API call answers 403 password_change_required.
   */
  must_change_password: boolean;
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
  /** "" when the account has no password yet (User.has_password false). */
  current_password: string;
  new_password: string;
}

export type Theme = "light" | "dark" | "system";

/** How pinned tabs show: the type icon only, a shortened or the whole title. */
export type PinnedTabs = "icon" | "short" | "full";

/** How large the tabs are; compact = a lower bar with narrower tabs. */
export type TabsMode = "normal" | "compact";

/** Text width of the read view. */
export type NoteWidth = "normal" | "wide" | "full";

/** Font of rendered notes (system fonts). */
export type NoteFont = "sans" | "serif" | "mono";

/** How tall the sidebar's rows are. */
export type SidebarDensity = "normal" | "compact";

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
  pinned_tabs: PinnedTabs;
  /** Open notes are tabs above the note; off = one note at a time, no tab bar. */
  show_tabs: boolean;
  tabs_mode: TabsMode;
  note_width: NoteWidth;
  note_font: NoteFont;
  /** px, 10–32; 0 = the same as note_text_size. */
  editor_text_size: number;
  editor_line_numbers: boolean;
  editor_word_wrap: boolean;
  /** The type /new starts with when none is asked for. */
  new_note_type: DocType;
  /** The sidebar shows the Calendar / Templates section. */
  sidebar_calendar: boolean;
  sidebar_templates: boolean;
  sidebar_density: SidebarDensity;
  /** Embeds load when they scroll into view, without a click. */
  embeds_autoload: boolean;
  /**
   * Keyboard shortcut overrides: action id → combo ("" = disabled), see
   * lib/shortcuts.ts. Only the changed ones; a PATCH replaces the whole map.
   */
  shortcuts: Record<string, string>;
  /** Effective colour theme (user override, else the config default). */
  color_theme: ColorTheme;
  /** "#rrggbb"; "" = the palette's own. PATCH "" resets to the config default. */
  accent_color: string;
  /** "#rrggbb"; "" = the palette's own. PATCH "" resets to the config default. */
  accent_text_color: string;
  /** PATCH "" resets to the config default. */
  start_view: StartView;
  notify_mention: NotifyMode;
  notify_change: NotifyMode;
  /** Effective name (the user's, else "BeDocu"), ≤ 64 runes. PATCH "" resets. */
  brand_name: string;
  /** Effective description, ≤ 280 runes, shown on Home. PATCH "" resets. */
  brand_description: string;
  /** The user's logo, else null (built-in). Carries ?v=. Read-only. */
  brand_logo_url: string | null;
}

/** GET /api/v1/branding (no session): what the login and public share pages need. */
export interface Branding {
  /** The built-in brand name ("BeDocu"). */
  name: string;
  /** Default colour theme (config). */
  color_theme: ColorTheme;
  /** Default accents; "" = the palette's own. */
  accent_color: string;
  accent_text_color: string;
  /** App version ("dev" for unstamped builds), shown on the login page. */
  version: string;
}

/** A sign-in method id (BEDOCU_AUTH_METHODS). */
export type AuthMethodId =
  | "password"
  | "email_code"
  | "magic_link"
  | "passkey"
  | "qr"
  | SSOMethodId;

/** A GUI-configured OAuth provider's method id: `sso:<provider id>`. */
export type SSOMethodId = `sso:${number}`;

/** Templates an SSO provider is created from (Go: internal/ssotemplates). */
export type SSOTemplate = "github" | "gitlab" | "google" | "oidc" | "custom";

/** What a template prefills: endpoints, scopes and the field mapping. */
export interface SSOTemplateValues {
  auth_url: string;
  token_url: string;
  userinfo_url: string;
  /** Space-separated. */
  scopes: string;
  field_subject: string;
  field_username: string;
  field_email: string;
  field_display_name: string;
  /** "" = use trust_email. */
  field_email_verified: string;
  trust_email: boolean;
}

/** One SSO provider template (Go: ssotemplates.Template), served with the provider list. */
export interface SSOTemplateInfo {
  id: SSOTemplate;
  label: string;
  /** A short line under the template picker. */
  hint: string;
  values: SSOTemplateValues;
}

/** One sign-in method the login page offers. Mirrors AuthMethod in Go. */
export interface AuthMethod {
  id: AuthMethodId;
  /** Button label (sso:*: the provider's name). */
  label: string;
  /** sso:* only: the template the provider was made from (its icon). */
  template?: SSOTemplate;
}

/** GET /api/v1/auth/methods (no session). Empty = no method configured. */
export interface AuthMethods {
  methods: AuthMethod[];
  /** Methods exist, but no active admin can use any of them. */
  admin_locked_out: boolean;
  /** The login page offers "Create an account" (BEDOCU_AUTH_SIGNUP). */
  signup: boolean;
}

/** Error codes /login/done carries after an SSO sign-in (query `error`). */
export type ExternalSignInError =
  | "sso_unavailable"
  | "state_mismatch"
  | "email_unverified"
  | "no_account"
  | "domain_not_allowed"
  | "account_disabled"
  | "identity_taken"
  | "cancelled"
  | "not_signed_in";

/**
 * Providers of a linked identity (user_identities.provider). "google" is a
 * legacy row of the removed built-in method: listed and unlinkable only.
 */
export type IdentityProvider = "google" | SSOMethodId;

/** GET /api/v1/me/identities item (Go: httpapi.Identity). */
export interface Identity {
  id: number;
  provider: IdentityProvider;
  /** Display name of the provider (sso:*: the provider's name). */
  label: string;
  /** sso:*: the provider's template; "" for built-in providers. */
  template: string;
  email: string;
  created_at: number;
  /** null until it is used to sign in. */
  last_used_at: number | null;
}

/** An API key (GET /api/v1/me/api-keys item, Go: httpapi.APIKeyResponse); never the key itself. */
export interface ApiKey {
  id: number;
  name: string;
  /** The public part: the key starts with bdk_<prefix>_. */
  prefix: string;
  /** "<resource>:read" | "<resource>:write"; write includes read. */
  scopes: string[];
  /** null = never. */
  expires_at: number | null;
  expired: boolean;
  created_at: number;
  /** null = never used. */
  last_used_at: number | null;
  last_used_ip: string;
}

/** A resource an API key can be limited to (Go: httpapi.ScopeInfo). */
export interface ScopeInfo {
  resource: string;
  /** It has a write scope besides read. */
  write: boolean;
}

/** GET /api/v1/me/api-keys (Go: httpapi.APIKeysResponse). */
export interface ApiKeyList {
  items: ApiKey[];
  scopes: ScopeInfo[];
  max_keys: number;
  max_expiry_days: number;
}

/** POST /api/v1/me/api-keys body. */
export interface CreateApiKeyRequest {
  name: string;
  scopes: string[];
  expires_at: number | null;
}

/** POST /api/v1/me/api-keys answer: the only time the whole key is shown. */
export interface CreatedApiKey extends ApiKey {
  key: string;
}

// OAuth provider (v9.0.0).

/** An app as its users see it (Go: httpapi.OAuthAppRef). */
export interface OAuthAppRef {
  id: number;
  name: string;
  logo_url: string | null;
}

/** GET /api/v1/oauth/authorize: what the consent page shows (Go: httpapi.OAuthRequestResponse). */
export interface OAuthRequest {
  app: OAuthAppRef;
  /** Where the user goes afterwards. */
  redirect_uri: string;
  scopes: string[];
  /** Allowed earlier. */
  granted: string[];
  /** Everything was allowed earlier: go on without asking. */
  consented: boolean;
  /** Not "": the request is wrong and the app has to hear it; go there. */
  redirect_to: string;
}

/** POST /api/v1/oauth/authorize body; "continue" works only while consent is remembered. */
export interface OAuthDecision {
  /** The query string of /oauth/authorize as the app sent it. */
  query: string;
  decision: "allow" | "deny" | "continue";
}

/** A registered app (Go: httpapi.OAuthAppResponse); never its secret. */
export interface OAuthApp {
  id: number;
  name: string;
  client_id: string;
  redirect_uris: string[];
  logo_url: string | null;
  enabled: boolean;
  created_at: number;
  updated_at: number;
}

/** GET /api/v1/admin/oauth-apps item (Go: httpapi.OAuthAppListItem). */
export interface OAuthAppListItem extends OAuthApp {
  /** null = deleted user. */
  created_by: UserRef | null;
  /** How many users authorized it. */
  users: number;
  last_used_at: number | null;
}

/** A new app or a new secret: the only times the client secret is shown. */
export interface OAuthAppWithSecret extends OAuthApp {
  client_secret: string;
}

/** An app a user authorized (Go: httpapi.OAuthGrantResponse). */
export interface OAuthGrant {
  id: number;
  app: OAuthAppRef;
  app_enabled: boolean;
  scopes: string[];
  created_at: number;
  last_used_at: number | null;
}

/** A user who authorized an app (Go: httpapi.OAuthAppUserResponse). */
export interface OAuthAppUser {
  /** Of the grant. */
  id: number;
  user: UserRef;
  display_name: string;
  scopes: string[];
  created_at: number;
  last_used_at: number | null;
}

/** A webhook (GET /api/v1/{me,admin}/webhooks item, Go: httpapi.WebhookResponse); never its secret. */
export interface Webhook {
  id: number;
  name: string;
  url: string;
  event_types: string[];
  /** Only the events of one project; project_id is null then when that one is gone. */
  project_limited: boolean;
  project_id: number | null;
  project_name: string;
  enabled: boolean;
  /** Why bedocu switched it off; "" = it is on, or was switched off by hand. */
  disabled_reason: "" | "failures" | "gone";
  /** What keeps it from sending: its secret can't be read, or its project is gone. */
  problem: "" | "secret" | "project";
  /** Failed deliveries in a row. */
  failure_count: number;
  /** Deliveries still to be sent. */
  pending: number;
  /** Those of them that failed before. */
  retrying: number;
  /** Username; "" = deleted user. */
  created_by: string;
  created_at: number;
  updated_at: number;
}

/** GET /api/v1/{me,admin}/webhooks (Go: httpapi.WebhooksResponse). */
export interface WebhookList {
  items: Webhook[];
  /** The event types a webhook here can subscribe to. */
  event_types: string[];
  max: number;
  /** false: BEDOCU_SECRET_KEY is not set, so none can be created. */
  secret_key_configured: boolean;
  /** http:// and private addresses are allowed. */
  allow_private: boolean;
}

/** POST /api/v1/{me,admin}/webhooks body. */
export interface CreateWebhookRequest {
  name: string;
  url: string;
  event_types: string[];
  /** null = every project. */
  project_id: number | null;
}

/** PATCH /api/v1/{me,admin}/webhooks/{id} body; absent = keep. */
export type UpdateWebhookRequest = Partial<CreateWebhookRequest> & { enabled?: boolean };

/** Answer of creating a webhook or rotating its secret: the only times it is shown. */
export interface WebhookWithSecret extends Webhook {
  secret: string;
}

/** One entry of a webhook's delivery log (Go: httpapi.WebhookDeliveryResponse). */
export interface WebhookDelivery {
  id: number;
  /** The X-Bedocu-Delivery header: the same for every attempt. */
  delivery: string;
  event_type: string;
  payload: Record<string, unknown>;
  status: "pending" | "ok" | "failed";
  attempts: number;
  /** null when no further attempt is planned. */
  next_attempt_at: number | null;
  /** The receiver's last answer; null = none. */
  status_code: number | null;
  error: string;
  created_at: number;
  delivered_at: number | null;
}

/** GET /api/v1/{me,admin}/webhooks/{id}/deliveries, newest first. */
export interface WebhookDeliveryPage extends Page<WebhookDelivery> {
  max_attempts: number;
}

/** A passkey of the signed-in user (GET /api/v1/me/passkeys item, Go: httpapi.Passkey). */
export interface Passkey {
  id: number;
  name: string;
  created_at: number;
  /** null until it is used to sign in. */
  last_used_at: number | null;
  /** Synced by the authenticator (iCloud Keychain, Google Password Manager, …). */
  backed_up: boolean;
}

/**
 * POST /me/passkeys/register/start and /auth/passkey/start: the WebAuthn
 * options in JSON form (base64url binaries), possibly wrapped as {publicKey}.
 */
export interface PasskeyOptionsResponse<T> {
  options: T | { publicKey: T };
}

/** POST /api/v1/auth/signup body (Go: httpapi.SignupRequest). */
export interface SignupRequest {
  username: string;
  password: string;
  display_name?: string;
}

/** POST /api/v1/auth/magic-link/verify answer (Go: httpapi.MagicLinkVerifyResponse). */
export interface MagicLinkVerifyResponse {
  /** null while confirm_required. */
  user: User | null;
  /** The link was opened in another browser than the one that asked for it. */
  confirm_required: boolean;
  /** The account needs a TOTP code next (POST /api/v1/auth/totp). */
  totp_required: boolean;
}

/**
 * What password login, email code and magic link verification answer instead
 * of their usual body when the account has two-factor on: the session starts
 * only after POST /api/v1/auth/totp (which answers that usual body).
 */
export interface TotpRequired {
  totp_required: true;
}

/** POST /api/v1/auth/totp body: one of the two. */
export type TotpVerifyRequest = { code: string } | { recovery_code: string };

/** GET /api/v1/me/totp (Go: httpapi.TotpStatus). */
export interface TotpStatus {
  enabled: boolean;
  /** unix ms; null while off. */
  enabled_at: number | null;
  recovery_codes_left: number;
  /** BEDOCU_SECRET_KEY is set: two-factor can be turned on. */
  available: boolean;
}

/** POST /api/v1/me/totp/setup answer. Shown once; never cached. */
export interface TotpSetup {
  /** Base32, no padding. */
  secret: string;
  /** otpauth:// URI the QR code encodes. */
  uri: string;
  /** The QR code of `uri` as an SVG document. */
  qr_svg: string;
}

/** POST /api/v1/me/totp/enable and /recovery-codes answer: shown once. */
export interface RecoveryCodes {
  recovery_codes: string[];
}

/** POST /api/v1/auth/qr/start answer. */
export interface QrStart {
  /** <BASE_URL>/qr/<id>: the approval page a signed-in device opens. */
  url: string;
  qr_svg: string;
  /** unix ms. */
  expires_at: number;
}

export type QrStatus = "pending" | "scanned" | "approved" | "denied" | "expired";

/** POST /api/v1/auth/qr/poll answer; `user` only with approved. */
export interface QrPoll {
  status: QrStatus;
  user?: User;
}

/** GET /api/v1/auth/qr/{id}: who asks to be signed in (the approving device sees it). */
export interface QrRequest {
  browser: string;
  os: string;
  ip: string;
  location: string;
  created_at: number;
  expires_at: number;
}

/** GET /api/v1/documents/recent row: a search hit without snippet. */
export interface RecentDocument extends Omit<SearchHit, "snippet"> {
  /** null = deleted user. */
  updated_by: UserRef | null;
}

/**
 * PATCH /api/v1/me/preferences body (Go: prefs.Patch). Absent fields are kept;
 * "" for color_theme, accent_color, accent_text_color or start_view resets to
 * the config default.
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
  /** Guests with its public share page open now; 0 unless I may see its insights. */
  guests: number;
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
  /** Manage at the root: its permissions and appearance (owner, admin or a manage entry). */
  can_manage: boolean;
  /** Can rename and delete it (owner or admin). */
  can_rename: boolean;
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
  /** The caller manages it: its permissions and appearance (v5.1.0). */
  can_manage: boolean;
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
export type DocType = "documentation" | "install" | "diagram" | "todo";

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
  /**
   * When the file was found changed outside bedocu (its mtime, unix ms);
   * null once the app saved the note again.
   */
  external_edit_at?: number | null;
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
  /** The note's type when the version was written; null for older versions (use the note's type). */
  type?: DocType | null;
  /** Set on the first version saved after the file was edited outside bedocu (when that edit was found). */
  external_edit_at?: number | null;
}

/**
 * Between versions: the note's links were rewritten because something it
 * links to was renamed or moved; no version was made (Go: httpapi.LinkMarker).
 */
export interface LinkMarker {
  at: number;
  reason: "rename" | "move";
  target_type: "document" | "folder" | "collection" | "project";
  /** The renamed or moved item's name. */
  name: string;
  /** notes/-relative paths before and after. */
  from: string;
  to: string;
  user: UserRef | null;
}

/** GET /api/v1/documents/{id}/versions (Go: httpapi.VersionPage). */
export interface VersionPage extends Page<VersionSummary> {
  /** Link rewrites that fall on this page, newest first. */
  markers: LinkMarker[];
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

/** State of a public link in Admin → Public links. */
export type AdminShareStatus = "live" | "expired" | "revoked";

/** GET /api/v1/admin/shares item (Go: httpapi.AdminShareResponse). */
export interface AdminShare extends Share {
  document_title: string;
  project_id: number;
  project_name: string;
  /** null = not revoked (an expired link carries the sweep's time = its expiry). */
  revoked_at: number | null;
  status: AdminShareStatus;
}

/** GET /api/v1/admin/shares filters (0 / absent = any). */
export interface AdminShareFilter {
  status: AdminShareStatus;
  project_id?: number;
  created_by?: number;
}

/** POST /api/v1/admin/shares/revoke answer item (Go: httpapi.ShareBulkResult). */
export interface ShareBulkResult {
  id: number;
  ok: boolean;
  /** Error code when !ok (not_found: unknown or no longer live). */
  error?: string;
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
  /** Ids of the embed providers that are on. */
  embeds: string[];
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
  /** Size limit of a personal logo upload. */
  max_logo_kb: number;
  /** Ids of the embed providers that are on (BEDOCU_EMBEDS, Admin → Integrations). */
  embeds: string[];
}

/** An embed provider in Admin → Integrations (Go: httpapi.EmbedProviderResponse). */
export interface EmbedProvider {
  id: string;
  label: string;
  enabled: boolean;
  /** BEDOCU_EMBEDS lists it: what Reset goes back to. */
  from_env: boolean;
  /** An admin switched it by hand; that wins over from_env. */
  overridden: boolean;
  updated_at: number | null;
  updated_by: UserRef | null;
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
  /** How the session signed in. */
  method: AuthMethodId;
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
  /** One action name (snake_case, e.g. "login"), usually with its category (v6.0.0). */
  action?: string;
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
  email_verified: boolean;
  display_name: string;
  roles: RoleRef[];
  is_admin: boolean;
  disabled: boolean;
  disabled_at: number | null;
  created_at: number;
  /** Last sign-in; kept after logout. null = never signed in. */
  last_login_at: number | null;
  session_count: number;
  /** Owned projects. */
  project_count: number;
  /** Two-factor (TOTP) is on. */
  totp_enabled: boolean;
  /** Attachments the user uploaded (v5.1.0). */
  attachments_count: number;
  /** Their total size in bytes. */
  attachments_bytes: number;
  /** The account has a password (v6.0.0). */
  has_password: boolean;
  /** The user must set a new password at the next request (v6.0.0). */
  must_change_password: boolean;
}

/** GET /api/v1/admin/users page (v6.0.0 adds invite_available). */
export interface AdminUserPage extends Page<AdminUser> {
  /** Invites can be mailed: mail works and password sign-in is on. */
  invite_available: boolean;
}

/** Filters of GET /api/v1/admin/users (v6.0.0); absent = any. */
export interface AdminUserFilter {
  /** Part of the username, display name or email. */
  q?: string;
  status?: "active" | "disabled";
  role_id?: number;
  group_id?: number;
  totp?: "on" | "off";
  /** "never" = never signed in; "30" / "90" = not in that many days (signed in before). */
  last_login?: "never" | "30" | "90";
}

/** POST /api/v1/admin/users/bulk action. */
export type AdminBulkAction =
  | "disable"
  | "enable"
  | "add_role"
  | "remove_role"
  | "add_group"
  | "revoke_sessions";

/** POST /api/v1/admin/users/bulk body (Go: httpapi.AdminBulkRequest). */
export interface AdminBulkRequest {
  ids: number[];
  action: AdminBulkAction;
  role_id?: number;
  group_id?: number;
}

/** One user's outcome of a bulk action (Go: httpapi.AdminBulkResult). */
export interface AdminBulkResult {
  id: number;
  ok: boolean;
  /** Error code; null when ok. */
  error: ErrorCode | null;
  message: string | null;
}

/** GET /api/v1/admin/users/{id}/detail (Go: httpapi.AdminUserDetail). */
export interface AdminUserDetail {
  groups: {
    id: number;
    name: string /** "" = added by an admin, "sso:<id>" = SSO sync. */;
    source: string;
  }[];
  /** Owned projects. */
  projects: { id: number; name: string; slug: string }[];
  passkeys: number;
  identities: Identity[];
}

/** GET /api/v1/admin/users/{id}/delete-preview (Go: httpapi.AdminDeletePreview). */
export interface AdminDeletePreview {
  /** Who gets the projects; null when none move. */
  new_owner: UserRef | null;
  projects: { id: number; name: string; new_name: string }[];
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
  /** Ask for a new password at the first sign-in (v6.0.0). */
  must_change_password?: boolean;
}

/** PATCH /api/v1/admin/users/{id} body (Go: httpapi.AdminUpdateUserRequest). Absent = keep. */
export interface AdminUpdateUserRequest {
  /** Counts as verified; "" removes it. */
  email?: string;
  display_name?: string;
  /** Mark the email verified or not by hand (v6.0.0). */
  email_verified?: boolean;
  /** Ask for a new password at the next request; needs a password (v6.0.0). */
  must_change_password?: boolean;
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
  /** Distinct tags of active notes (v7.0.0). */
  tags: number;
  /** The database engine and its server version (v5.1.0). */
  database: AdminStatsDatabase;
  /** Signed-in sessions that are neither expired nor idle (v6.0.0). */
  sessions_active: number;
  /** Notes open in an editor right now (edit locks). */
  locks_active: number;
  /** The last 30 UTC days, oldest first, today last. */
  activity: AdminActivityDay[];
  /** What needs an admin's attention, most urgent first. */
  warnings: AdminWarning[];
  /** Disk use in bytes (v6.0.0, cached up to a minute); null when not measured. */
  storage: AdminStatsStorage | null;
}

/** Go: httpapi.AdminStatsStorage. Bytes; the parts don't overlap. */
export interface AdminStatsStorage {
  /** notes/ without the archive and the projects' attachments. */
  notes: number;
  attachments: number;
  archive: number;
  /** SQLite file + WAL, or the database server's own size. */
  database: number;
  /** data/ without the database (avatars, emojis, logos, ...). */
  data: number;
}

/** A role binding, user entry or group entry on a project root (Go: httpapi.ProjectShareEntry). */
export interface ProjectShareEntry {
  kind: "role" | "user" | "group";
  id: number;
  name: string;
  access: "view" | "read" | "write" | "manage";
}

/** GET /api/v1/admin/projects item (Go: httpapi.AdminProjectResponse, v6.0.0). */
export interface AdminProject extends Project {
  /** Notes, attachments and archive on disk (cached up to a minute). */
  size_bytes: number;
  collections_count: number;
  archived_count: number;
  attachments_count: number;
  /** Newest note save (active or archived) or project change, unix ms. */
  last_change_at: number;
  /** Roles, then users, then groups. */
  shared_with: ProjectShareEntry[];
}

/** A resolved access level (Go: rbac.EffectiveLevel); full = admin or owner. */
export type EffectiveLevel = "none" | "view" | "read" | "write" | "manage" | "full";

/** Why a user has a level (Go: httpapi.AccessSourceResponse). */
export interface AccessSource {
  kind: "admin" | "owner" | "role" | "user" | "group";
  /** The role, user or group; absent for admin and owner. */
  id?: number;
  name: string;
  level: EffectiveLevel;
  /** A collection entry replacing the same subject's project entry. */
  override: boolean;
}

/** The level at one location and its sources. */
export interface LocationAccess {
  level: EffectiveLevel;
  sources: AccessSource[];
}

/** GET /api/v1/admin/access?user_id=&project_id= (Go: httpapi.AdminAccessResponse, v6.0.0). */
export interface EffectiveAccess {
  user: {
    id: number;
    username: string;
    display_name: string;
    is_admin: boolean;
    disabled: boolean;
  };
  project: { id: number; name: string; owner_id: number; owner_username: string };
  root: LocationAccess;
  collections: (LocationAccess & { id: number; name: string })[];
}

/** One UTC day of the dashboard activity chart (Go: httpapi.AdminActivityDay). */
export interface AdminActivityDay {
  /** YYYY-MM-DD (UTC). */
  day: string;
  sign_ins: number;
  /** Notes created. */
  created: number;
  /** Distinct notes saved. */
  edited: number;
}

export type AdminWarningCode =
  | "sso_provider_error"
  | "secret_key_missing"
  | "mail_unavailable"
  | "blacklist_flags_open"
  | "documents_missing"
  | "single_admin"
  | "webhook_events_dropped";

/** A dashboard warning (Go: httpapi.AdminWarning). */
export interface AdminWarning {
  code: AdminWarningCode;
  message: string;
  /** How many things it is about, when that is countable. */
  count?: number;
}

/** Go: httpapi.AdminStatsDatabase. */
export interface AdminStatsDatabase {
  engine: "sqlite" | "postgres" | "mariadb";
  /** Server version, e.g. "3.50.4", "17.2", "11.4.2". */
  version: string;
}

/** One env variable behind a sign-in method or mail (Go: httpapi.AuthSetting). */
export interface AdminAuthSetting {
  env: string;
  /** "" = not set; secrets are masked ("••••") when set. */
  value: string;
  /** Value hidden: show only set / not set. */
  secret: boolean;
}

export type AdminAuthMethodStatus = "ok" | "off" | "not_implemented" | "error";

/** One sign-in method's state (Go: httpapi.AdminAuthMethod). */
export interface AdminAuthMethod {
  id: string;
  label: string;
  /** Listed in BEDOCU_AUTH_METHODS. */
  enabled: boolean;
  /** Offered on the login page. */
  available: boolean;
  status: AdminAuthMethodStatus;
  error?: string;
  settings: AdminAuthSetting[];
}

/** The mail transport's state (Go: httpapi.AdminAuthMail). */
export interface AdminAuthMail {
  mode: "off" | "smtp" | "dev";
  status: "ok" | "off" | "error";
  error?: string;
  settings: AdminAuthSetting[];
}

/** GET /api/v1/admin/auth (Go: httpapi.AdminAuthResponse). */
export interface AdminAuthResponse {
  methods: AdminAuthMethod[];
  mail: AdminAuthMail;
  /** Email domains a new account may use (empty = any). */
  allowed_domains: string[];
  /** Self sign-up from the login page (BEDOCU_AUTH_SIGNUP). */
  signup: boolean;
  code_ttl_seconds: number;
  link_ttl_seconds: number;
  /** Users may turn on two-factor (BEDOCU_SECRET_KEY is set). */
  totp_available: boolean;
  overview: AdminAuthOverview;
}

/** Active accounts by their sign-in options (Go: httpapi.AdminAuthOverview). */
export interface AdminAuthOverview {
  users: number;
  admins: number;
  users_with_totp: number;
  admins_with_totp: number;
  /** Accounts none of the offered methods works for (QR never counts). */
  users_without_method: number;
  /** The first 50 of them, by id. */
  without_method: UserRef[];
}

/** POST /api/v1/admin/auth/mail/test answer. */
export interface MailTestResult {
  to: string;
  /** BEDOCU_MAIL_DEV: written to the server log, not sent. */
  dev: boolean;
}

/** One check of a provider connection test (Go: ssoproviders.Check). */
export interface ProviderTestCheck {
  /** discovery | authorization_endpoint | userinfo_endpoint | client_credentials */
  name: string;
  ok: boolean;
  detail: string;
}

/** POST /api/v1/admin/auth/providers/{id}/test answer. */
export interface ProviderTestResult {
  /** Every check passed. */
  ok: boolean;
  checks: ProviderTestCheck[];
}

export type AdminSSOProviderStatus = "ok" | "off" | "error";

/** Where an SSO provider was declared: the admin GUI or BEDOCU_SSO_PROVIDERS. */
export type AdminSSOProviderSource = "gui" | "env";

/** One OAuth provider, added in the GUI or declared in .env (Go: httpapi.AdminSSOProvider). */
export interface AdminSSOProvider {
  id: number;
  name: string;
  source: AdminSSOProviderSource;
  /** The key in BEDOCU_SSO_PROVIDERS ("" for GUI providers). */
  env_key: string;
  /**
   * Still listed in BEDOCU_SSO_PROVIDERS: read-only here except `enabled`
   * (other PATCH fields and DELETE answer 409 provider_managed_by_env; the
   * switch survives restarts). An env provider removed from .env is not
   * managed, disabled, and can only be deleted.
   */
  managed: boolean;
  template: SSOTemplate;
  client_id: string;
  /** A client secret is stored (it is never returned). */
  has_secret: boolean;
  auth_url: string;
  token_url: string;
  userinfo_url: string;
  /** Space-separated. */
  scopes: string;
  field_subject: string;
  field_username: string;
  field_email: string;
  field_display_name: string;
  /** "" = use trust_email. */
  field_email_verified: string;
  /** Userinfo key with the user's groups ("" = no group sync, v5.1.0). */
  field_groups: string;
  /** Claimed group whose members get the admin role ("" = off). */
  admin_group: string;
  trust_email: boolean;
  enabled: boolean;
  position: number;
  /** Register this at the provider. */
  redirect_url: string;
  status: AdminSSOProviderStatus;
  error?: string;
  created_at: number;
  updated_at: number;
  /** Accounts linked through this provider. */
  identities_count: number;
  /** Last sign-in through one of them; null = never. */
  last_used_at: number | null;
}

/** GET /api/v1/admin/auth/providers. */
export interface AdminSSOProvidersResponse {
  items: AdminSSOProvider[];
  /** BEDOCU_SECRET_KEY is set: secrets can be stored. */
  secret_key_configured: boolean;
  /** The provider templates (the server is their single source, decided 2026-12-15). */
  templates: SSOTemplateInfo[];
}

/** POST /api/v1/admin/auth/providers body; PATCH takes any subset. */
export interface AdminSSOProviderInput {
  name: string;
  template: SSOTemplate;
  client_id: string;
  /** On PATCH, "" or absent keeps the stored secret. */
  client_secret?: string;
  auth_url: string;
  token_url: string;
  userinfo_url: string;
  scopes: string;
  field_subject: string;
  field_username: string;
  field_email: string;
  field_display_name: string;
  field_email_verified: string;
  field_groups: string;
  admin_group: string;
  trust_email: boolean;
  enabled: boolean;
}

/** POST /api/v1/admin/auth/providers/discover answer (Go: httpapi.DiscoverResponse). */
export interface ProviderDiscovery {
  auth_url: string;
  token_url: string;
  userinfo_url: string;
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

/** Access of a user or group ACL entry: the role levels plus manage (permissions, appearance). */
export type AclAccess = AccessLevel | "manage";

/** One user's ACL entry on a project or collection (Go: httpapi.PermissionUser; v5.1.0). */
export interface PermissionUser {
  user_id: number;
  username: string;
  display_name: string;
  access: AclAccess;
}

/** One group's ACL entry on a project or collection (Go: httpapi.PermissionGroup; v5.1.0). */
export interface PermissionGroup {
  group_id: number;
  group_name: string;
  access: AclAccess;
}

/** GET/PUT/DELETE /api/v1/projects/{id}/permissions[/...]. */
export interface ProjectPermissions {
  /** Sorted by role name. */
  bindings: PermissionBinding[];
  /** Roles that may be bound, sorted by name. */
  roles: PermissionRole[];
  /** User entries. */
  users: PermissionUser[];
  /** Group entries. */
  groups: PermissionGroup[];
}

/** GET/PUT/DELETE /api/v1/collections/{id}/permissions[/...]. */
export interface CollectionPermissions {
  /** The project's bindings. */
  inherited: PermissionBinding[];
  /** Overrides on this collection (only for roles bound to the project). */
  overrides: PermissionBinding[];
  /** Roles bound to the project: the ones an override can target. */
  roles: PermissionRole[];
  /** The project's user entries (the users an override can target). */
  inherited_users: PermissionUser[];
  /** The project's group entries (the groups an override can target). */
  inherited_groups: PermissionGroup[];
  override_users: PermissionUser[];
  override_groups: PermissionGroup[];
}

/** GET /api/v1/admin/groups item (Go: httpapi.GroupResponse; v5.1.0). */
export interface Group {
  id: number;
  name: string;
  member_count: number;
  created_at: number;
  updated_at: number;
  /** Projects the group has an entry on (v6.0.0), by name. */
  projects: GroupProjectRef[];
}

/** One project a group has an entry on (Go: httpapi.GroupProjectRef). */
export interface GroupProjectRef {
  project_id: number;
  project_name: string;
  access: "view" | "read" | "write" | "manage";
}

/** GET /api/v1/admin/groups/{id}/members item (Go: httpapi.GroupMember). */
export interface GroupMember {
  user_id: number;
  username: string;
  display_name: string;
  /** "" = added by an admin, "sso:<id>" = synced from an SSO provider. */
  source: string;
  /** The SSO provider's name for an "sso:<id>" source; "" otherwise or when it is gone. */
  source_name: string;
  created_at: number;
}

/** A user in GET /api/v1/directory. */
export interface DirectoryUser {
  id: number;
  username: string;
  display_name: string;
}

/** A group in GET /api/v1/directory. */
export interface DirectoryGroup {
  id: number;
  name: string;
}

/** GET /api/v1/directory?q=&limit= (any signed-in user; at most 20 of each). */
export interface Directory {
  users: DirectoryUser[];
  groups: DirectoryGroup[];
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
  /** Uploaded avatar; null = generated initials. */
  avatar_url: string | null;
}

/** One notification (Go: httpapi.Notification). Timestamps are unix ms. */
export interface Notification {
  id: number;
  /**
   * mention: I was @mentioned; change: a note I follow was edited; flagged
   * (admins): a save matched a flagged content blacklist rule;
   * webhook_disabled: bedocu switched off a webhook that kept failing.
   */
  kind: "mention" | "change" | "flagged" | "webhook_disabled";
  /** Who caused it; null = deleted user, or bedocu itself (webhook_disabled). */
  actor: UserRef | null;
  /** The note it is about; null for webhook_disabled. */
  document: { id: number; title: string } | null;
  /** The switched-off webhook; null for the other kinds. instance: an instance-wide one. */
  webhook: { id: number; name: string; instance: boolean } | null;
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
  /**
   * Project the content's attachments were uploaded into (a new template
   * whose scope changed afterwards): the linked ones are copied into project_id.
   */
  attachments_from?: number;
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

/** GET /api/v1/admin/emojis item (Go: httpapi.AdminEmojiResponse). */
export interface AdminEmoji extends CustomEmoji {
  /** Active notes whose text contains :name:. */
  usage_count: number;
}

/** POST /api/v1/admin/emojis/import answer (Go: emojis.ImportResult). */
export interface EmojiImportResult {
  /** Names of the new emojis. */
  created: string[];
  /** Images whose name an emoji already has. */
  skipped: { file: string; name: string }[];
  /** Files that could not be used. */
  issues: { file: string; error: string }[];
}

// ---------------------------------------------------------------- blacklist

/** What a blacklist rule checks (Go: blacklist rule kind). */
export type BlacklistKind = "email" | "username" | "ip" | "content";

/** block: sign-up rules (email, username, ip); reject | flag: content rules. */
export type BlacklistAction = "block" | "reject" | "flag";

/** GET /api/v1/admin/blacklist/rules item (Go: httpapi.BlacklistRule). Timestamps are unix ms. */
export interface BlacklistRule {
  id: number;
  kind: BlacklistKind;
  pattern: string;
  /** Go RE2, case-insensitive; false = plain matching (see the kind). */
  is_regex: boolean;
  action: BlacklistAction;
  note: string;
  /** null = deleted user. */
  created_by: UserRef | null;
  created_at: number;
  updated_at: number;
  /** How often the rule blocked, rejected or flagged (written about a second late). */
  hit_count: number;
  /** null = never. */
  last_hit_at: number | null;
}

/** POST /api/v1/admin/blacklist/test body: a pattern tried without saving. */
export interface BlacklistTestInput {
  kind: BlacklistKind;
  pattern: string;
  is_regex: boolean;
  input: string;
}

/** POST /api/v1/admin/blacklist/test answer: what matched ("" = no match). */
export interface BlacklistTestResult {
  match: boolean;
  text: string;
}

/** GET /api/v1/admin/blacklist/export, also the import body (Go: httpapi.BlacklistExport). */
export interface BlacklistExport {
  version: 1;
  rules: Pick<BlacklistRule, "kind" | "pattern" | "is_regex" | "action" | "note">[];
}

/** POST /api/v1/admin/blacklist/import answer (Go: blacklist.ImportResult). */
export interface BlacklistImportResult {
  created: number;
  /** Same kind, pattern and is_regex as an existing rule. */
  skipped: number;
  /** index: position in rules, from 0. */
  issues: { index: number; pattern: string; error: string }[];
}

/** POST /api/v1/admin/blacklist/rules (PATCH takes the same fields, partial; kind is fixed). */
export interface BlacklistRuleInput {
  kind: BlacklistKind;
  pattern: string;
  is_regex: boolean;
  action: BlacklistAction;
  note: string;
}

/** GET /api/v1/admin/blacklist/flags item (Go: httpapi.BlacklistFlag). */
export interface BlacklistFlag {
  id: number;
  document: {
    id: number;
    title: string;
    project_id: number;
    project_name: string;
    dir: string;
    archived: boolean;
  };
  /** null = the rule was deleted. */
  rule: { id: number; pattern: string; is_regex: boolean } | null;
  /** Who saved the note; null = deleted user. */
  user: UserRef | null;
  /** The text that matched. */
  match: string;
  created_at: number;
  resolved_at: number | null;
  resolved_by: UserRef | null;
}

/** A note a tag rename or remove left alone (Go: httpapi.TagRewriteSkip). */
export interface TagRewriteSkip {
  id: number;
  title: string;
  reason: "read_only" | "locked" | "conflict" | "content_blocked" | "error";
}

/** Answer of POST /api/v1/tags/rename and /tags/remove (Go: httpapi.TagRewriteResult). */
export interface TagRewriteResult {
  /** Notes rewritten. */
  changed: number;
  skipped: TagRewriteSkip[];
  /** More notes than one call rewrites carry the tag: run it again. */
  remaining: boolean;
}

/** GET /api/v1/tags row (Go: httpapi.TagCount): a tag and how many readable notes use it. */
export interface TagCount {
  /** Lower case; "/" nests ("linux/arch"). */
  tag: string;
  count: number;
}

/** GET /api/v1/tags/documents answer: notes with exactly that tag, by title. */
export type TagDocumentsPage = Page<RecentDocument>;

/**
 * One frame of the live event stream (GET /api/v1/events, v8.0.0): what
 * changed, by ids and changed field names; never note content. Go:
 * internal/events.Event without user_ids.
 */
export interface LiveEvent {
  seq: number;
  /** Unix ms. */
  time: number;
  /** "<area>.<verb>", e.g. "document.updated". */
  type: string;
  /** 0 or absent = the system. */
  actor_id?: number;
  project_id?: number;
  collection_id?: number;
  document_id?: number;
  prev_project_id?: number;
  prev_collection_id?: number;
  /** Changed field names (e.g. "title", "content", "location"). */
  fields?: string[];
  meta?: Record<string, unknown>;
}

/** A live presentation of a note (in memory on the server, one per note). */
export interface Presentation {
  presenter: UserRef;
  /** 0-based slide the presenter shows. */
  slide: number;
  slides: number;
  /** Viewers following it now. */
  followers: number;
  started_at: number;
  expires_at: number;
}

/** GET/PUT /documents/{id}/presentation and PUT .../presentation/viewers. */
export interface PresentationResponse {
  presentation: Presentation | null;
}
