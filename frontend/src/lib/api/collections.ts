// Collections: the level between a project and its folders (v2.0.0
// hierarchy Project → Collection → Folder → Document). A collection is a
// directory directly under notes/<project>/. Anyone who can write the
// project root manages its collections; a collection may override a role's
// project access (lib/api/permissions.ts), so rows carry effective flags.
import {
  type QueryClient,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Appearance } from "./projects";
import type { Collection, MoveFolderResponse } from "./types";

/** A project's collections, in display order (server order). */
export function collectionsQueryOptions(projectId: number) {
  return queryOptions({
    queryKey: queryKeys.collections(projectId),
    queryFn: async ({ signal }) =>
      (await api.get<{ items: Collection[] }>(`projects/${projectId}/collections`, { signal }))
        .items,
  });
}

/** Collections of one project. Pass enabled: false (or projectId null) to skip loading. */
export function useCollections(projectId: number | null, opts?: { enabled?: boolean }) {
  return useQuery({
    ...collectionsQueryOptions(projectId ?? 0),
    enabled: projectId !== null && (opts?.enabled ?? true),
  });
}

/**
 * Refetches what a change to a project's collections affects: the
 * collection list and the document list (a note's `dir` holds the
 * collection's slug), plus open notes, whose path may have changed.
 */
function invalidateProject(qc: QueryClient, projectId: number) {
  void qc.invalidateQueries({ queryKey: queryKeys.collections(projectId) });
  return qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(projectId) });
}

export function useCreateCollection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ projectId, name }: { projectId: number; name: string }) =>
      api.post<Collection>(`projects/${projectId}/collections`, { name }),
    onSuccess: (created) => {
      // Visible right away (e.g. picked in a location picker), then refetch for order.
      qc.setQueryData<Collection[]>(
        queryKeys.collections(created.project_id),
        (old) => old && [...old, created],
      );
      return qc.invalidateQueries({ queryKey: queryKeys.collections(created.project_id) });
    },
  });
}

/** Renames a collection; its directory (the slug) follows, so do its notes' paths. */
export function useRenameCollection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) =>
      api.patch<Collection>(`collections/${id}`, { name }),
    onSuccess: (renamed) => {
      qc.setQueryData<Collection[]>(queryKeys.collections(renamed.project_id), (old) =>
        old?.map((c) => (c.id === renamed.id ? renamed : c)),
      );
      void qc.invalidateQueries({ queryKey: queryKeys.documentsAll });
      return invalidateProject(qc, renamed.project_id);
    },
  });
}

/** Changes a collection's icon and/or color (write access to its project). */
export function useUpdateCollectionAppearance() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: number } & Appearance) =>
      api.patch<Collection>(`collections/${id}`, body),
    onSuccess: (updated) => {
      qc.setQueryData<Collection[]>(queryKeys.collections(updated.project_id), (old) =>
        old?.map((c) => (c.id === updated.id ? updated : c)),
      );
      return qc.invalidateQueries({ queryKey: queryKeys.collections(updated.project_id) });
    },
  });
}

/** Moves a collection, with every note in it, to another project. */
export function useMoveCollection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, projectId }: { id: number; projectId: number; fromProjectId: number }) =>
      api.post<Collection>(`collections/${id}/move`, { project_id: projectId }),
    onSuccess: (moved, { fromProjectId }) => {
      void invalidateProject(qc, fromProjectId);
      void invalidateProject(qc, moved.project_id);
      void qc.invalidateQueries({ queryKey: queryKeys.documentsAll });
      void qc.invalidateQueries({ queryKey: queryKeys.archiveAll });
      return qc.invalidateQueries({ queryKey: queryKeys.projects }); // document_count
    },
  });
}

export interface MoveFolderVars {
  /** Source collection and its project. */
  collectionId: number;
  projectId: number;
  /** Folder path inside the source collection, e.g. "api/v2". */
  folder: string;
  /** Target collection (same or another project) and its project. */
  toCollectionId: number;
  toProjectId: number;
  /** Parent folder inside the target collection ("" = its root). */
  parent: string;
}

/**
 * Moves a folder, with everything in it, to parent/<last segment> of a
 * collection (same or another project). Notes' paths change, so open notes
 * are refetched (the document route then follows the new path).
 */
export function useMoveFolder() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: MoveFolderVars) =>
      api.post<MoveFolderResponse>(`collections/${v.collectionId}/folders/move`, {
        folder: v.folder,
        collection_id: v.toCollectionId,
        parent: v.parent,
      }),
    onSuccess: (moved, { projectId }) => {
      void invalidateProject(qc, projectId);
      if (moved.project_id !== projectId) {
        void invalidateProject(qc, moved.project_id);
        void qc.invalidateQueries({ queryKey: queryKeys.projects }); // document_count
      }
      return qc.invalidateQueries({ queryKey: queryKeys.documentsAll });
    },
  });
}

/** Deletes an empty collection (archived notes count: else 409 collection_not_empty). */
export function useDeleteCollection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id }: { id: number; projectId: number }) =>
      api.delete<void>(`collections/${id}`),
    onSuccess: (_data, { id, projectId }) => {
      qc.setQueryData<Collection[]>(queryKeys.collections(projectId), (old) =>
        old?.filter((c) => c.id !== id),
      );
      return invalidateProject(qc, projectId);
    },
  });
}
