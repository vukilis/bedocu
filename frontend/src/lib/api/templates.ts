// Templates (v2.3.0): reusable note bodies. Workspace templates
// (project_id null) are usable by everyone and managed by admins; project
// templates by anyone who can read / write the project.
import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { CreateTemplateRequest, Template, UpdateTemplateRequest } from "./types";

/** Every template the user can use: workspace ones first, then per project (server order). */
export const templatesQueryOptions = queryOptions({
  queryKey: queryKeys.templates,
  queryFn: async ({ signal }) =>
    (await api.get<{ items: Template[] }>("templates", { signal })).items,
});

export function useTemplates(opts?: { enabled?: boolean }) {
  return useQuery({ ...templatesQueryOptions, enabled: opts?.enabled ?? true });
}

/** One template with its content. */
export function templateQueryOptions(id: number) {
  return queryOptions({
    queryKey: queryKeys.template(id),
    queryFn: ({ signal }) => api.get<Template>(`templates/${id}`, { signal }),
  });
}

export function useTemplate(id: number, opts?: { enabled?: boolean }) {
  return useQuery({ ...templateQueryOptions(id), enabled: opts?.enabled ?? true });
}

/** Templates usable for a note in projectId: workspace ones plus that project's. */
export function templatesFor(
  templates: readonly Template[] | undefined,
  projectId: number | null | undefined,
): Template[] {
  return (templates ?? []).filter((t) => t.project_id === null || t.project_id === projectId);
}

export function useCreateTemplate() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: CreateTemplateRequest) => api.post<Template>("templates", body),
    onSuccess: (t) => {
      qc.setQueryData(queryKeys.template(t.id), t);
      return qc.invalidateQueries({ queryKey: queryKeys.templates });
    },
  });
}

export function useUpdateTemplate() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: UpdateTemplateRequest & { id: number }) =>
      api.patch<Template>(`templates/${id}`, body),
    onSuccess: (t) => {
      qc.setQueryData(queryKeys.template(t.id), t);
      return qc.invalidateQueries({ queryKey: queryKeys.templates });
    },
  });
}

export function useDeleteTemplate() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.delete<void>(`templates/${id}`),
    // The deleted template's own query is left to garbage collection: removing
    // it now would make a still-mounted editor refetch it (404).
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.templates }),
  });
}
