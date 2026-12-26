// TanStack Query keys. Keep every key here so invalidation stays greppable.
export const queryKeys = {
  me: ["me"] as const,
  /** GET /me/preferences (effective: user row over server defaults). */
  preferences: ["preferences"] as const,
  /** GET /projects (readable set). */
  projects: ["projects"] as const,
  /** Prefix of every per-project document list. */
  projectDocumentsAll: ["projectDocuments"] as const,
  /** GET /projects/{id}/documents (all pages). */
  projectDocuments: (projectId: number) => ["projectDocuments", projectId] as const,
  /** Prefix of every per-document query (document, versions, shares). */
  documentsAll: ["documents"] as const,
  /** GET /documents/{id}. */
  document: (id: number) => ["documents", id] as const,
  /** GET /documents/resolve?path= (a /docs/... path → note id). */
  documentPath: (splat: string) => ["documentPath", splat] as const,
  /** GET /documents/{id}/lock (who is editing the note). */
  documentLock: (id: number) => ["documents", id, "lock"] as const,
  /** GET /documents/{id}/presentation (a live presentation of the note). */
  presentation: (id: number) => ["documents", id, "presentation"] as const,
  /** GET /documents/{id}/versions (all pages). */
  versions: (docId: number) => ["documents", docId, "versions"] as const,
  /** GET /documents/{id}/versions/{vid}. */
  version: (docId: number, versionId: number) =>
    ["documents", docId, "versions", versionId] as const,
  /** GET /me/identities (linked SSO accounts). */
  myIdentities: ["myIdentities"] as const,
  /** GET /me/passkeys. */
  myPasskeys: ["myPasskeys"] as const,
  /** GET /me/totp (two-factor state). */
  myTotp: ["myTotp"] as const,
  /** GET /me/api-keys. */
  myApiKeys: ["myApiKeys"] as const,
  /** GET /me/webhooks or /admin/webhooks, with each webhook's deliveries below it. */
  webhooks: (scope: "me" | "admin") => ["webhooks", scope] as const,
  /** GET /{me,admin}/webhooks/{id}/deliveries. */
  webhookDeliveries: (scope: "me" | "admin", id: number) =>
    ["webhooks", scope, id, "deliveries"] as const,
  /** GET /auth/qr/{id} (a QR sign-in request, seen by the approving device). */
  qrRequest: (id: string) => ["qrRequest", id] as const,
  /** GET /openapi.json. */
  openApi: ["openApi"] as const,
  /** GET /me/sessions. */
  mySessions: ["mySessions"] as const,
  /** Prefix of every log list (own and admin). */
  logsAll: ["logs"] as const,
  /** GET /me/logs or /admin/logs with filters (all loaded pages). */
  logs: (scope: "me" | "admin", filter: object) => ["logs", scope, filter] as const,
  /** GET /config. */
  clientConfig: ["clientConfig"] as const,
  /** Prefix of every admin query (invalidate after any admin mutation). */
  adminAll: ["admin"] as const,
  /** GET /admin/users (all pages). */
  adminUsers: ["admin", "users"] as const,
  /** GET /admin/users/{id}/sessions. */
  adminUserSessions: (userId: number) => ["admin", "users", userId, "sessions"] as const,
  /** GET /admin/users/{id}/api-keys. */
  adminUserApiKeys: (userId: number) => ["admin", "users", userId, "api-keys"] as const,
  /** GET /admin/users with filters (v6.0.0; all loaded pages). */
  adminUsersFiltered: (filter: object) => ["admin", "users", "list", filter] as const,
  /** GET /admin/users/{id}/detail. */
  adminUserDetail: (userId: number) => ["admin", "users", userId, "detail"] as const,
  /** GET /admin/users/{id}/delete-preview. */
  adminUserDeletePreview: (userId: number) => ["admin", "users", userId, "delete-preview"] as const,
  /** GET /admin/roles. */
  adminRoles: ["admin", "roles"] as const,
  /** GET /admin/groups. */
  adminGroups: ["admin", "groups"] as const,
  /** GET /admin/groups/{id}/members. */
  adminGroupMembers: (groupId: number) => ["admin", "groups", groupId, "members"] as const,
  /** GET /admin/projects. */
  adminProjects: ["admin", "projects"] as const,
  /** GET /admin/stats. */
  adminStats: ["admin", "stats"] as const,
  /** GET /admin/access?user_id=&project_id= (effective access check). */
  adminAccess: (userId: number, projectId: number) =>
    ["admin", "access", userId, projectId] as const,
  /** GET /admin/auth (sign-in methods and mail, read-only). */
  adminAuth: ["admin", "auth"] as const,
  /** GET /admin/auth/providers (SSO providers from the GUI). */
  adminSSOProviders: ["admin", "sso-providers"] as const,
  /** GET /admin/blacklist/rules. */
  adminBlacklistRules: ["admin", "blacklist", "rules"] as const,
  /** GET /admin/blacklist/flags?status= (all loaded pages). */
  adminBlacklistFlags: (status: "open" | "resolved") =>
    ["admin", "blacklist", "flags", status] as const,
  /** Prefix of every archive list. */
  archiveAll: ["archive"] as const,
  /** GET /archive?project_id= (all loaded pages; 0 = every project). */
  archive: (projectId: number) => ["archive", projectId] as const,
  /** Prefix of every attachments list. */
  attachmentsAll: ["attachments"] as const,
  /** GET /attachments?project_id= (all loaded pages; 0 = every project). */
  attachments: (projectId: number) => ["attachments", projectId] as const,
  /** GET /about. */
  about: ["about"] as const,
  /** GET /search?q=&project=&type=&tag= (first page; type "" = all, tag "" = any). */
  search: (q: string, projectId: number, type: string, tag = "") =>
    ["search", q, projectId, type, tag] as const,
  /** GET /documents/{id}/views (viewer insights, all loaded pages). */
  views: (docId: number) => ["documents", docId, "views"] as const,
  /** GET /documents/{id}/shares (live public links). */
  shares: (docId: number) => ["documents", docId, "shares"] as const,
  /** GET /admin/shares (all loaded pages). */
  adminShares: ["admin", "shares"] as const,
  /** GET /documents/{id}/backlinks (notes that link here). */
  backlinks: (docId: number) => ["documents", docId, "backlinks"] as const,
  /** GET /documents/{id}/subscription (do I follow the note?). */
  subscription: (docId: number) => ["documents", docId, "subscription"] as const,
  /** Prefix of every per-project collection list. */
  collectionsAll: ["collections"] as const,
  /** GET /projects/{id}/collections. */
  collections: (projectId: number) => ["collections", projectId] as const,
  /** Prefix of every permissions query (project bindings, collection overrides). */
  permissionsAll: ["permissions"] as const,
  /** GET /projects/{id}/permissions. */
  projectPermissions: (projectId: number) => ["permissions", "project", projectId] as const,
  /** GET /collections/{id}/permissions. */
  collectionPermissions: (collectionId: number) =>
    ["permissions", "collection", collectionId] as const,
  /** GET /directory?q= (users and groups for the ACL pickers). */
  directory: (q: string) => ["directory", q] as const,
  /** GET /projects/{id}/members (users who can read it: @mentions). */
  projectMembers: (projectId: number) => ["projectMembers", projectId] as const,
  /** Prefix of every notification query (list + unread count). */
  notificationsAll: ["notifications"] as const,
  /** GET /me/notifications (all loaded pages). */
  notifications: ["notifications", "list"] as const,
  /** GET /me/notifications/unread. */
  notificationsUnread: ["notifications", "unread"] as const,
  /** GET /me/notifications/calendar?from=&to= (unread per day); unread = the bell's count, so a new one refetches. */
  notificationDays: (range: object, unread: number) =>
    ["notifications", "calendar", range, unread] as const,
  /** GET /me/notifications?from=&to= (the calendar's day or range; all loaded pages). */
  notificationsInRange: (range: object) => ["notifications", "range", range] as const,
  /** Prefix of every template query (lists and single templates). */
  templatesAll: ["templates"] as const,
  /** GET /templates (every usable template). */
  templates: ["templates", "list"] as const,
  /** GET /templates/{id} (with content). */
  template: (id: number) => ["templates", id] as const,
  /** GET /emojis (custom emojis). */
  emojis: ["emojis"] as const,
  // OAuth provider (v9.0.0).
  /** GET /oauth/authorize?<query> (the consent page). */
  oauthRequest: (query: string) => ["oauthRequest", query] as const,
  /** GET /me/oauth-grants (Settings → Authorized apps). */
  myOAuthGrants: ["myOAuthGrants"] as const,
  /** GET /admin/oauth-apps. */
  adminOAuthApps: ["admin", "oauth-apps"] as const,
  /** GET /admin/oauth-apps/{id}/grants. */
  adminOAuthAppUsers: (id: number) => ["admin", "oauth-apps", id, "grants"] as const,
  /** GET /admin/users/{id}/oauth-grants. */
  adminUserOAuthGrants: (userId: number) => ["admin", "users", userId, "oauth-grants"] as const,
  /** GET /admin/embeds (embed providers and their switches). */
  adminEmbeds: ["admin", "embeds"] as const,
  /** GET /admin/emojis (with usage counts). */
  adminEmojis: ["admin", "emojis"] as const,
  /** GET /auth/methods (no session). */
  authMethods: ["authMethods"] as const,
  /** GET /branding (no session). */
  branding: ["branding"] as const,
  /** GET /documents/recent?project_id= (0 = every project). */
  recentDocuments: (projectId: number) => ["recentDocuments", projectId] as const,
  /** Prefix of every calendar query (day counts and note lists). */
  calendarAll: ["calendar"] as const,
  /** GET /documents/calendar?from=&to=&field=&project_id= (counts per day). */
  calendarDays: (filter: object) => ["calendar", "days", filter] as const,
  /** GET /documents/recent?from=&to=&field=&project_id= (all loaded pages). */
  calendarDocuments: (filter: object) => ["calendar", "documents", filter] as const,
  /** GET /documents/calendar/summary?from=&to=&project_id= (unread = the bell's count). */
  calendarSummary: (filter: object, unread: number) =>
    ["calendar", "summary", filter, unread] as const,
  /** Prefix of every tag query (tag lists and the notes of a tag). */
  tagsAll: ["tags"] as const,
  /** GET /tags?project_id=&type= (0 / "" = all). */
  tags: (projectId: number, type: string) => ["tags", "list", projectId, type] as const,
  /** GET /tags/documents?tag=&type=&project_id= (all loaded pages; type "" / project 0 = all). */
  tagDocuments: (tag: string, type: string, projectId = 0) =>
    ["tags", "documents", tag, type, projectId] as const,
  /** GET /public/shares/{token}. */
  publicShare: (token: string) => ["publicShare", token] as const,
};
