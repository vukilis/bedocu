// Project permissions and collection overrides (v2.4.0), managed from the
// project/collection side panel by admins and the project owner. A
// collection override narrows or widens a role's project binding; it only
// counts while the role is bound to the project.
import {
  type QueryClient,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { AccessLevel, AclAccess, CollectionPermissions, ProjectPermissions } from "./types";

export function projectPermissionsQueryOptions(projectId: number) {
  return queryOptions({
    queryKey: queryKeys.projectPermissions(projectId),
    queryFn: ({ signal }) =>
      api.get<ProjectPermissions>(`projects/${projectId}/permissions`, { signal }),
  });
}

/** A project's role bindings (manager only). */
export function useProjectPermissions(projectId: number, opts?: { enabled?: boolean }) {
  return useQuery({ ...projectPermissionsQueryOptions(projectId), enabled: opts?.enabled ?? true });
}

export function collectionPermissionsQueryOptions(collectionId: number) {
  return queryOptions({
    queryKey: queryKeys.collectionPermissions(collectionId),
    queryFn: ({ signal }) =>
      api.get<CollectionPermissions>(`collections/${collectionId}/permissions`, { signal }),
  });
}

/** A collection's inherited bindings and overrides (manager of its project only). */
export function useCollectionPermissions(collectionId: number, opts?: { enabled?: boolean }) {
  return useQuery({
    ...collectionPermissionsQueryOptions(collectionId),
    enabled: opts?.enabled ?? true,
  });
}

/**
 * What a permission change affects: the permission answers (a project
 * binding change drops overrides), the admin views of roles, and the
 * effective flags on projects, collections and notes.
 */
function invalidateAccess(qc: QueryClient, projectId: number) {
  void qc.invalidateQueries({ queryKey: queryKeys.permissionsAll });
  void qc.invalidateQueries({ queryKey: queryKeys.adminAll });
  void qc.invalidateQueries({ queryKey: queryKeys.collections(projectId) });
  void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(projectId) });
  void qc.invalidateQueries({ queryKey: queryKeys.documentsAll });
  return qc.invalidateQueries({ queryKey: queryKeys.projects });
}

export interface ProjectPermissionVars {
  projectId: number;
  roleId: number;
}

/** Binds a role to a project (or changes its access level). */
export function useSetProjectPermission() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ projectId, roleId, access }: ProjectPermissionVars & { access: AccessLevel }) =>
      api.put<ProjectPermissions>(`projects/${projectId}/permissions/${roleId}`, { access }),
    onSuccess: (data, { projectId }) => {
      qc.setQueryData(queryKeys.projectPermissions(projectId), data);
      return invalidateAccess(qc, projectId);
    },
  });
}

/** Unbinds a role from a project; its overrides on the project's collections go too. */
export function useDeleteProjectPermission() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ projectId, roleId }: ProjectPermissionVars) =>
      api.delete<ProjectPermissions>(`projects/${projectId}/permissions/${roleId}`),
    onSuccess: (data, { projectId }) => {
      qc.setQueryData(queryKeys.projectPermissions(projectId), data);
      return invalidateAccess(qc, projectId);
    },
  });
}

export interface CollectionPermissionVars {
  collectionId: number;
  /** The collection's project (its lists are refetched). */
  projectId: number;
  roleId: number;
}

/** Sets a role's override on a collection (400 role_not_bound if the role has no project binding). */
export function useSetCollectionPermission() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      collectionId,
      roleId,
      access,
    }: CollectionPermissionVars & { access: AccessLevel }) =>
      api.put<CollectionPermissions>(`collections/${collectionId}/permissions/${roleId}`, {
        access,
      }),
    onSuccess: (data, { collectionId, projectId }) => {
      qc.setQueryData(queryKeys.collectionPermissions(collectionId), data);
      return invalidateAccess(qc, projectId);
    },
  });
}

/** Removes a role's override on a collection (it inherits the project binding again). */
export function useDeleteCollectionPermission() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ collectionId, roleId }: CollectionPermissionVars) =>
      api.delete<CollectionPermissions>(`collections/${collectionId}/permissions/${roleId}`),
    onSuccess: (data, { collectionId, projectId }) => {
      qc.setQueryData(queryKeys.collectionPermissions(collectionId), data);
      return invalidateAccess(qc, projectId);
    },
  });
}

// ---------------------------------------------------------------- users and groups (v5.1.0)

/** Kind of an ACL entry's subject (besides roles). */
export type AclSubjectKind = "user" | "group";

export interface SubjectPermissionVars {
  /** "projects" or "collections". */
  scope: "projects" | "collections";
  /** The project or collection id. */
  id: number;
  /** The project the location belongs to (its lists are refetched). */
  projectId: number;
  kind: AclSubjectKind;
  subjectId: number;
}

function subjectPath({ scope, id, kind, subjectId }: SubjectPermissionVars): string {
  return `${scope}/${id}/permissions/${kind === "user" ? "users" : "groups"}/${subjectId}`;
}

/**
 * Sets a user's or group's entry on a project or collection (view, read,
 * write or manage). A collection entry needs a project entry for the same
 * subject (400 subject_not_bound).
 */
export function useSetSubjectPermission() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (vars: SubjectPermissionVars & { access: AclAccess }) =>
      api.put<unknown>(subjectPath(vars), { access: vars.access }),
    onSuccess: (_data, { projectId }) => invalidateAccess(qc, projectId),
  });
}

/** Removes a user's or group's entry (a project entry takes its collection entries along). */
export function useDeleteSubjectPermission() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (vars: SubjectPermissionVars) => api.delete<unknown>(subjectPath(vars)),
    onSuccess: (_data, { projectId }) => invalidateAccess(qc, projectId),
  });
}
