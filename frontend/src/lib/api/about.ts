import { queryOptions, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { About } from "./types";

export const aboutQueryOptions = queryOptions({
  queryKey: queryKeys.about,
  queryFn: ({ signal }) => api.get<About>("about", { signal }),
  // Build info only changes with a new binary.
  staleTime: Number.POSITIVE_INFINITY,
});

/** Version, build date and Go runtime of the server. */
export function useAbout() {
  return useQuery(aboutQueryOptions);
}
