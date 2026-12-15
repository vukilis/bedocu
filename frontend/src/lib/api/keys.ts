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
  /** GET /documents/{id}/versions (all pages). */
  versions: (docId: number) => ["documents", docId, "versions"] as const,
  /** GET /documents/{id}/versions/{vid}. */
  version: (docId: number, versionId: number) =>
    ["documents", docId, "versions", versionId] as const,
  /** GET /me/identities (linked Google and SSO accounts). */
  myIdentities: ["myIdentities"] as const,
  /** GET /me/passkeys. */
  myPasskeys: ["myPasskeys"] as const,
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
  /** GET /admin/roles. */
  adminRoles: ["admin", "roles"] as const,
  /** GET /admin/projects. */
  adminProjects: ["admin", "projects"] as const,
  /** GET /admin/stats. */
  adminStats: ["admin", "stats"] as const,
  /** GET /admin/auth (sign-in methods and mail, read-only). */
  adminAuth: ["admin", "auth"] as const,
  /** GET /admin/auth/providers (SSO providers from the GUI). */
  adminSSOProviders: ["admin", "sso-providers"] as const,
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
  /** GET /search?q=&project=&type= (first page; type "" = all). */
  search: (q: string, projectId: number, type: string) => ["search", q, projectId, type] as const,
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
  /** GET /projects/{id}/members (users who can read it: @mentions). */
  projectMembers: (projectId: number) => ["projectMembers", projectId] as const,
  /** Prefix of every notification query (list + unread count). */
  notificationsAll: ["notifications"] as const,
  /** GET /me/notifications (all loaded pages). */
  notifications: ["notifications", "list"] as const,
  /** GET /me/notifications/unread. */
  notificationsUnread: ["notifications", "unread"] as const,
  /** Prefix of every template query (lists and single templates). */
  templatesAll: ["templates"] as const,
  /** GET /templates (every usable template). */
  templates: ["templates", "list"] as const,
  /** GET /templates/{id} (with content). */
  template: (id: number) => ["templates", id] as const,
  /** GET /emojis (custom emojis). */
  emojis: ["emojis"] as const,
  /** GET /auth/methods (no session). */
  authMethods: ["authMethods"] as const,
  /** GET /branding (no session). */
  branding: ["branding"] as const,
  /** GET /documents/recent?project_id= (0 = every project). */
  recentDocuments: (projectId: number) => ["recentDocuments", projectId] as const,
  /** GET /public/shares/{token}. */
  publicShare: (token: string) => ["publicShare", token] as const,
};
