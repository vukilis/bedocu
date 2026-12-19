import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  BlacklistExport,
  BlacklistFlag,
  BlacklistImportResult,
  BlacklistRule,
  BlacklistRuleInput,
  BlacklistTestInput,
  BlacklistTestResult,
  Page,
} from "./types";

// Admin → Blacklist (/api/v1/admin/blacklist/...). Admin only.

const FLAGS_PAGE_SIZE = 50;

export function useBlacklistRules() {
  return useQuery({
    queryKey: queryKeys.adminBlacklistRules,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: BlacklistRule[] }>("admin/blacklist/rules", { signal })).items,
  });
}

function useRuleMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.adminBlacklistRules }),
  });
}

export function useCreateBlacklistRule() {
  return useRuleMutation((body: BlacklistRuleInput) =>
    api.post<BlacklistRule>("admin/blacklist/rules", body),
  );
}

/** Partial update; the kind can't change. */
export function useUpdateBlacklistRule() {
  return useRuleMutation(
    ({ id, ...body }: Partial<Omit<BlacklistRuleInput, "kind">> & { id: number }) =>
      api.patch<BlacklistRule>(`admin/blacklist/rules/${id}`, body),
  );
}

export function useDeleteBlacklistRule() {
  return useRuleMutation((id: number) => api.delete<void>(`admin/blacklist/rules/${id}`));
}

/** Notes that matched a flagged content rule, newest first. */
export function useBlacklistFlags(status: "open" | "resolved") {
  return useInfiniteQuery({
    queryKey: queryKeys.adminBlacklistFlags(status),
    queryFn: ({ pageParam, signal }) => {
      const qs = new URLSearchParams({ status, limit: String(FLAGS_PAGE_SIZE) });
      if (pageParam) qs.set("cursor", pageParam);
      return api.get<Page<BlacklistFlag>>(`admin/blacklist/flags?${qs}`, { signal });
    },
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  });
}

export function useResolveBlacklistFlag() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.post<void>(`admin/blacklist/flags/${id}/resolve`),
    onSuccess: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminBlacklistFlags("open") }),
        qc.invalidateQueries({ queryKey: queryKeys.adminBlacklistFlags("resolved") }),
      ]),
  });
}

/** Tries a pattern against a sample without saving it. */
export function useTestBlacklistPattern() {
  return useMutation({
    mutationFn: (body: BlacklistTestInput) =>
      api.post<BlacklistTestResult>("admin/blacklist/test", body),
  });
}

/** Download URL of every rule as JSON (GET, so a plain link works). */
export const BLACKLIST_EXPORT_URL = "/api/v1/admin/blacklist/export";

/** Imports an export; rules that exist (kind, pattern, regex) are skipped. */
export function useImportBlacklist() {
  return useRuleMutation((body: BlacklistExport) =>
    api.post<BlacklistImportResult>("admin/blacklist/import", body),
  );
}
