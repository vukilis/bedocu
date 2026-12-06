import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Category, DocumentSummary, Page } from "./types";

/** Readable categories: owned first, then by name (server order). */
export const categoriesQueryOptions = queryOptions({
  queryKey: queryKeys.categories,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Category[] }>("categories", { signal })).items,
});

export function useCategories() {
  return useQuery(categoriesQueryOptions);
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
