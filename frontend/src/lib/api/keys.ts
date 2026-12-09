// TanStack Query keys. Keep every key here so invalidation stays greppable.
export const queryKeys = {
  me: ["me"] as const,
  /** GET /me/preferences (effective: user row over server defaults). */
  preferences: ["preferences"] as const,
  /** GET /categories (readable set). */
  categories: ["categories"] as const,
  /** Prefix of every per-category document list. */
  categoryDocumentsAll: ["categoryDocuments"] as const,
  /** GET /categories/{id}/documents (all pages). */
  categoryDocuments: (categoryId: number) => ["categoryDocuments", categoryId] as const,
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
  /** GET /admin/categories. */
  adminCategories: ["admin", "categories"] as const,
  /** Prefix of every archive list. */
  archiveAll: ["archive"] as const,
  /** GET /archive?category_id= (all loaded pages; 0 = every category). */
  archive: (categoryId: number) => ["archive", categoryId] as const,
  /** Prefix of every attachments list. */
  attachmentsAll: ["attachments"] as const,
  /** GET /attachments?category_id= (all loaded pages; 0 = every category). */
  attachments: (categoryId: number) => ["attachments", categoryId] as const,
  /** GET /about. */
  about: ["about"] as const,
  /** GET /search?q=&category= (first page). */
  search: (q: string, categoryId: number) => ["search", q, categoryId] as const,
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
  /** GET /categories/{id}/members (users who can read it: @mentions). */
  categoryMembers: (categoryId: number) => ["categoryMembers", categoryId] as const,
  /** Prefix of every notification query (list + unread count). */
  notificationsAll: ["notifications"] as const,
  /** GET /me/notifications (all loaded pages). */
  notifications: ["notifications", "list"] as const,
  /** GET /me/notifications/unread. */
  notificationsUnread: ["notifications", "unread"] as const,
  /** GET /public/shares/{token}. */
  publicShare: (token: string) => ["publicShare", token] as const,
};
