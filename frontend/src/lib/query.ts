import { MutationCache, QueryCache, QueryClient } from "@tanstack/react-query";
import { isApiError } from "./api/client";

export interface QueryClientHooks {
  /** Called when any query or mutation fails with 401 unauthorized (session gone). */
  onUnauthorized?: () => void;
}

/** True for "your session is gone" (not for a failed login, which is invalid_credentials). */
export function isUnauthorized(error: unknown): boolean {
  return isApiError(error) && error.status === 401 && error.code === "unauthorized";
}

export function createQueryClient(hooks: QueryClientHooks = {}): QueryClient {
  const onError = (error: unknown) => {
    if (isUnauthorized(error)) hooks.onUnauthorized?.();
  };
  return new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({ onError }),
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        refetchOnWindowFocus: false,
        // Client errors (4xx) won't fix themselves; retry only network/5xx.
        retry: (failureCount, error) =>
          failureCount < 2 && !(isApiError(error) && error.status >= 400 && error.status < 500),
      },
    },
  });
}
