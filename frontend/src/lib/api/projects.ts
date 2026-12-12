import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { renameFolderPath } from "@/lib/folders";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { DocumentSummary, Page, Project, RenameFolderResponse } from "./types";

/**
 * Visible projects: owned first, then by name (server order). Includes
 * view-only ones (can_read false: titles, no content).
 */
export const projectsQueryOptions = queryOptions({
  queryKey: queryKeys.projects,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Project[] }>("projects", { signal })).items,
});

export function useProjects() {
  return useQuery(projectsQueryOptions);
}

/** Projects with content the user can read somewhere (root or a collection). */
export function readableProjects(projects: readonly Project[] | undefined): Project[] {
  return (projects ?? []).filter((c) => c.can_read_any);
}

/** Projects the user can create/edit documents in somewhere (root or a collection). */
export function writableProjects(projects: readonly Project[] | undefined): Project[] {
  return (projects ?? []).filter((c) => c.can_write_any);
}

/** Fetches every page of a project's (non-archived) documents, sorted by title. */
export async function fetchProjectDocuments(
  projectId: number,
  signal?: AbortSignal,
): Promise<DocumentSummary[]> {
  const out: DocumentSummary[] = [];
  let cursor: string | null = null;
  do {
    const qs = new URLSearchParams({ limit: "100" });
    if (cursor) qs.set("cursor", cursor);
    const page: Page<DocumentSummary> = await api.get<Page<DocumentSummary>>(
      `projects/${projectId}/documents?${qs}`,
      { signal },
    );
    out.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return out;
}

export function projectDocumentsQueryOptions(projectId: number) {
  return queryOptions({
    queryKey: queryKeys.projectDocuments(projectId),
    queryFn: ({ signal }) => fetchProjectDocuments(projectId, signal),
  });
}

/** Documents of one project (all pages). Pass enabled: false to load lazily (e.g. on expand). */
export function useProjectDocuments(projectId: number, opts?: { enabled?: boolean }) {
  return useQuery({ ...projectDocumentsQueryOptions(projectId), enabled: opts?.enabled ?? true });
}

export function useCreateProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string }) => api.post<Project>("projects", body),
    onSuccess: (created) => {
      // Visible right away (e.g. selected in the note's project picker), then refetch for order.
      qc.setQueryData<Project[]>(queryKeys.projects, (old) => old && [...old, created]);
      return qc.invalidateQueries({ queryKey: queryKeys.projects });
    },
  });
}

export function useRenameProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) =>
      api.patch<Project>(`projects/${id}`, { name }),
    onSuccess: (renamed) => {
      qc.setQueryData<Project[]>(queryKeys.projects, (old) =>
        old?.map((c) => (c.id === renamed.id ? renamed : c)),
      );
      return qc.invalidateQueries({ queryKey: queryKeys.projects });
    },
  });
}

/** Icon and color of a project or collection ("" = default). */
export interface Appearance {
  icon?: string;
  color?: string;
}

/** Changes a project's icon and/or color (owner or admin). */
export function useUpdateProjectAppearance() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: number } & Appearance) =>
      api.patch<Project>(`projects/${id}`, body),
    onSuccess: (updated) => {
      qc.setQueryData<Project[]>(queryKeys.projects, (old) =>
        old?.map((c) => (c.id === updated.id ? updated : c)),
      );
      return qc.invalidateQueries({ queryKey: queryKeys.projects });
    },
  });
}

export interface RenameFolderVars {
  /** The project the collection is in (its document list is patched). */
  projectId: number;
  /** The collection the folder is in; folders exist only inside one. */
  collectionId: number;
  /** Current folder path inside the collection, e.g. "api/v2". */
  folder: string;
  /** New last segment; the server slugifies it ("V 3" → "v-3"). */
  name: string;
}

/**
 * Renames a folder's last segment; its documents (and sub-folders) follow.
 * The documents get a new version and a new path, so open notes refetch.
 * Answers the folder's new path inside the collection.
 */
export function useRenameFolder() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ collectionId, folder, name }: RenameFolderVars) =>
      api.post<RenameFolderResponse>(`collections/${collectionId}/folders/rename`, {
        folder,
        name,
      }),
    onSuccess: ({ folder }, { projectId, collectionId, folder: from }) => {
      // Patch the list right away so the tree doesn't flash the old folder.
      qc.setQueryData<DocumentSummary[]>(queryKeys.projectDocuments(projectId), (old) =>
        old?.map((d) => {
          if (d.collection_id !== collectionId) return d;
          const f = renameFolderPath(d.folder, from, folder);
          if (f === d.folder) return d;
          // dir = <collection-slug>/<folder>; folder was non-empty, so is the new one.
          const dir = d.dir.slice(0, d.dir.length - d.folder.length) + f;
          return { ...d, folder: f, dir, version: d.version + 1 };
        }),
      );
      void qc.invalidateQueries({ queryKey: queryKeys.projectDocuments(projectId) });
      return qc.invalidateQueries({ queryKey: queryKeys.documentsAll });
    },
  });
}

export function useDeleteProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`projects/${id}`),
    onSuccess: (_data, id) => {
      qc.removeQueries({ queryKey: queryKeys.projectDocuments(id) });
      return qc.invalidateQueries({ queryKey: queryKeys.projects });
    },
  });
}
