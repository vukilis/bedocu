import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { ClientConfig } from "./types";

export const clientConfigQueryOptions = queryOptions({
  queryKey: queryKeys.clientConfig,
  queryFn: ({ signal }) => api.get<ClientConfig>("config", { signal }),
  // Changes on restart, and embeds when an admin switches a provider (useSwitchEmbed
  // invalidates it; other open pages follow on their next load, like their CSP).
  staleTime: Number.POSITIVE_INFINITY,
});

/** Server settings the SPA needs (base URL, upload limits, ...). */
export function useClientConfig() {
  return useQuery(clientConfigQueryOptions);
}
