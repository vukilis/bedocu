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

/**
 * Resets every preference of Settings → Preferences to its default and
 * removes the personal logo (DELETE /me/preferences); shortcuts stay.
 */
export function useResetPreferences() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.delete<Preferences>("me/preferences"),
    onSuccess: (prefs) => qc.setQueryData(queryKeys.preferences, prefs),
  });
}

/** Uploads the user's personal logo (POST /me/logo); answers the new preferences. */
export function useUploadMyLogo() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (file: File) => {
      const form = new FormData();
      form.append("file", file);
      return api.post<Preferences>("me/logo", form);
    },
    onSuccess: (prefs) => qc.setQueryData(queryKeys.preferences, prefs),
  });
}

/** Removes the user's personal logo (back to the workspace logo). */
export function useDeleteMyLogo() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => api.delete<void>("me/logo"),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.preferences }),
  });
}
