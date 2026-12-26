import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type { EmbedProvider } from "./types";

// Admin → Integrations: embed providers (/api/v1/admin/embeds). Admin only.

export function useAdminEmbeds() {
  return useQuery({
    queryKey: queryKeys.adminEmbeds,
    queryFn: async ({ signal }) =>
      (await api.get<{ items: EmbedProvider[] }>("admin/embeds", { signal })).items,
  });
}

/** Turns a provider on or off; enabled null = back to what BEDOCU_EMBEDS says. */
export function useSwitchEmbed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, enabled }: { id: string; enabled: boolean | null }) => {
      if (enabled === null) await api.delete<void>(`admin/embeds/${id}`);
      else await api.patch<EmbedProvider>(`admin/embeds/${id}`, { enabled });
    },
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.adminEmbeds }),
        qc.invalidateQueries({ queryKey: queryKeys.clientConfig }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}
