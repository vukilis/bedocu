import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, isApiError } from "./client";
import { queryKeys } from "./keys";
import type { AuthSessionResponse, LoginRequest, User } from "./types";

/**
 * Fetches the current user. Resolves to null (not an error) when logged out.
 * Uses the session probe, which answers 200 with user null instead of a 401,
 * so a logged-out visit logs no failed request.
 */
export async function fetchMe(signal?: AbortSignal): Promise<User | null> {
  try {
    return (await api.get<AuthSessionResponse>("auth/session", { signal })).user;
  } catch (e) {
    if (isApiError(e) && e.status === 401) return null;
    throw e;
  }
}

export const meQueryOptions = queryOptions({
  queryKey: queryKeys.me,
  queryFn: ({ signal }) => fetchMe(signal),
  staleTime: 5 * 60_000,
});

/** The current user, or null when logged out. */
export function useMe() {
  return useQuery(meQueryOptions);
}

export function useLogin() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: LoginRequest) => api.post<User>("auth/login", body),
    onSuccess: (user) => {
      // Drop anything cached for a previous user, then seed /me.
      queryClient.clear();
      queryClient.setQueryData(queryKeys.me, user);
    },
  });
}

export function useLogout() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => api.post<void>("auth/logout"),
    // Even if the request fails (e.g. session already gone), forget the user locally.
    onSettled: () => {
      queryClient.clear();
      queryClient.setQueryData(queryKeys.me, null);
    },
  });
}

/**
 * Returns a same-origin path to go to after login. Anything that is not an
 * absolute path on this origin (e.g. "//evil.example", "https://...") falls
 * back to "/", so ?redirect= can't be used as an open redirect.
 */
export function safeRedirect(target: unknown): string {
  if (typeof target !== "string" || !target.startsWith("/") || target.startsWith("//")) return "/";
  if (target.includes("\\") || target.startsWith("/login")) return "/";
  return target;
}
