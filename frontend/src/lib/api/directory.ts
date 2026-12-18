// Users and groups a manager may pick for an ACL entry or a group membership
// (GET /api/v1/directory, any signed-in user, v5.1.0).
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Directory } from "./types";

export const DIRECTORY_DEBOUNCE_MS = 200;

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(t);
  }, [value, ms]);
  return v;
}

/**
 * Searches the directory for `q` (debounced; an empty query lists the first
 * users and groups). Disabled until `enabled` (e.g. while a picker is open).
 */
export function useDirectory(q: string, opts?: { enabled?: boolean }) {
  const term = useDebounced(q.trim(), DIRECTORY_DEBOUNCE_MS);
  return useQuery({
    queryKey: queryKeys.directory(term),
    queryFn: ({ signal }) => {
      const qs = new URLSearchParams({ q: term, limit: "20" });
      return api.get<Directory>(`directory?${qs}`, { signal });
    },
    enabled: opts?.enabled ?? true,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}
