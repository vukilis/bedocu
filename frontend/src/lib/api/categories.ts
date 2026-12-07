import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { renameFolderPath } from "@/lib/folders";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Category, DocumentSummary, Page, RenameFolderResponse } from "./types";

/**
 * Visible categories: owned first, then by name (server order). Includes
 * view-only ones (can_read false: titles, no content).
 */
export const categoriesQueryOptions = queryOptions({
  queryKey: queryKeys.categories,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Category[] }>("categories", { signal })).items,
});

export function useCategories() {
  return useQuery(categoriesQueryOptions);
}

/** Categories whose content the user can read (view-only ones left out). */
export function readableCategories(categories: readonly Category[] | undefined): Category[] {
  return (categories ?? []).filter((c) => c.can_read);
}

/** Categories the user can create/edit documents in (owned + role can_write). */
export function writableCategories(categories: readonly Category[] | undefined): Category[] {
  return (categories ?? []).filter((c) => c.can_write);
}

/** Fetches every page of a category's (non-archived) documents, sorted by title. */
export async function fetchCategoryDocuments(
  categoryId: number,
  signal?: AbortSignal,
): Promise<DocumentSummary[]> {
  const out: DocumentSummary[] = [];
  let cursor: string | null = null;
  do {
    const qs = new URLSearchParams({ limit: "100" });
    if (cursor) qs.set("cursor", cursor);
    const page: Page<DocumentSummary> = await api.get<Page<DocumentSummary>>(
      `categories/${categoryId}/documents?${qs}`,
      { signal },
    );
    out.push(...page.items);
    cursor = page.next_cursor;
  } while (cursor);
  return out;
}

export function categoryDocumentsQueryOptions(categoryId: number) {
  return queryOptions({
    queryKey: queryKeys.categoryDocuments(categoryId),
    queryFn: ({ signal }) => fetchCategoryDocuments(categoryId, signal),
  });
}

/** Documents of one category (all pages). Pass enabled: false to load lazily (e.g. on expand). */
export function useCategoryDocuments(categoryId: number, opts?: { enabled?: boolean }) {
  return useQuery({ ...categoryDocumentsQueryOptions(categoryId), enabled: opts?.enabled ?? true });
}

export function useCreateCategory() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { name: string }) => api.post<Category>("categories", body),
    onSuccess: (created) => {
      // Visible right away (e.g. selected in the note's category picker), then refetch for order.
      qc.setQueryData<Category[]>(queryKeys.categories, (old) => old && [...old, created]);
      return qc.invalidateQueries({ queryKey: queryKeys.categories });
    },
  });
}

export function useRenameCategory() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) =>
      api.patch<Category>(`categories/${id}`, { name }),
    onSuccess: (renamed) => {
      qc.setQueryData<Category[]>(queryKeys.categories, (old) =>
        old?.map((c) => (c.id === renamed.id ? renamed : c)),
      );
      return qc.invalidateQueries({ queryKey: queryKeys.categories });
    },
  });
}

export interface RenameFolderVars {
  categoryId: number;
  /** Current folder path, e.g. "api/v2". */
  folder: string;
  /** New last segment; the server slugifies it ("V 3" → "v-3"). */
  name: string;
}

/**
 * Renames a folder's last segment; its documents (and sub-folders) follow.
 * The documents get a new version and a new path, so open notes refetch.
 */
export function useRenameFolder() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ categoryId, ...body }: RenameFolderVars) =>
      api.post<RenameFolderResponse>(`categories/${categoryId}/folders/rename`, body),
    onSuccess: ({ folder }, { categoryId, folder: from }) => {
      // Patch the list right away so the tree doesn't flash the old folder.
      qc.setQueryData<DocumentSummary[]>(queryKeys.categoryDocuments(categoryId), (old) =>
        old?.map((d) => {
          const f = renameFolderPath(d.folder, from, folder);
          return f === d.folder ? d : { ...d, folder: f, version: d.version + 1 };
        }),
      );
      void qc.invalidateQueries({ queryKey: queryKeys.categoryDocuments(categoryId) });
      return qc.invalidateQueries({ queryKey: queryKeys.documentsAll });
    },
  });
}

export function useDeleteCategory() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`categories/${id}`),
    onSuccess: (_data, id) => {
      qc.removeQueries({ queryKey: queryKeys.categoryDocuments(id) });
      return qc.invalidateQueries({ queryKey: queryKeys.categories });
    },
  });
}
