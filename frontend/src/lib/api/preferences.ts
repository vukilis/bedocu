import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { Preferences, PreferencesPatch } from "./types";

export const preferencesQueryOptions = queryOptions({
  queryKey: queryKeys.preferences,
  queryFn: ({ signal }) => api.get<Preferences>("me/preferences", { signal }),
  staleTime: 5 * 60_000,
});

/** The current user's effective preferences (their values over the server defaults). */
export function usePreferences(opts?: { enabled?: boolean }) {
  return useQuery({ ...preferencesQueryOptions, enabled: opts?.enabled ?? true });
}

/** Updates preferences; the response (the new effective set) replaces the cache. */
export function useUpdatePreferences() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (patch: PreferencesPatch) => api.patch<Preferences>("me/preferences", patch),
    onSuccess: (prefs) => qc.setQueryData(queryKeys.preferences, prefs),
  });
}
