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
  /** GET /documents/{id}. */
  document: (id: number) => ["documents", id] as const,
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
};
