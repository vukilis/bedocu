import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import { queryKeys } from "./keys";
import type {
  CreateWebhookRequest,
  UpdateWebhookRequest,
  Webhook,
  WebhookDelivery,
  WebhookDeliveryPage,
  WebhookList,
  WebhookWithSecret,
} from "./types";

// Webhooks (v9.0.0): the user's own (Settings → Webhooks) and the
// instance-wide ones (Admin → Applications); same API below another prefix.

export type WebhookScope = "me" | "admin";

/** How often the list and the log are refetched while deliveries wait. */
const PENDING_REFETCH_MS = 5000;

/** GET /{me,admin}/webhooks. */
export function useWebhooks(scope: WebhookScope) {
  return useQuery({
    queryKey: queryKeys.webhooks(scope),
    queryFn: ({ signal }) => api.get<WebhookList>(`${scope}/webhooks`, { signal }),
    refetchInterval: (q) =>
      q.state.data?.items.some((w) => w.pending > 0) ? PENDING_REFETCH_MS : false,
  });
}

/** GET /{me,admin}/webhooks/{id}/deliveries, newest first. */
export function useWebhookDeliveries(scope: WebhookScope, id: number) {
  return useInfiniteQuery({
    queryKey: queryKeys.webhookDeliveries(scope, id),
    queryFn: ({ pageParam, signal }) =>
      api.get<WebhookDeliveryPage>(
        `${scope}/webhooks/${id}/deliveries?limit=25${pageParam ? `&cursor=${pageParam}` : ""}`,
        { signal },
      ),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.next_cursor,
    refetchInterval: (q) =>
      q.state.data?.pages.some((p) => p.items.some((d) => d.status === "pending"))
        ? PENDING_REFETCH_MS
        : false,
  });
}

function useWebhookMutation<TVars, TData>(
  scope: WebhookScope,
  fn: (vars: TVars) => Promise<TData>,
) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.webhooks(scope) }),
        qc.invalidateQueries({ queryKey: queryKeys.logsAll }),
      ]),
  });
}

/** Creates a webhook; the answer holds its signing secret, shown only once. */
export function useCreateWebhook(scope: WebhookScope) {
  return useWebhookMutation(scope, (req: CreateWebhookRequest) =>
    api.post<WebhookWithSecret>(`${scope}/webhooks`, req),
  );
}

export function useUpdateWebhook(scope: WebhookScope) {
  return useWebhookMutation(scope, ({ id, patch }: { id: number; patch: UpdateWebhookRequest }) =>
    api.patch<Webhook>(`${scope}/webhooks/${id}`, patch),
  );
}

export function useDeleteWebhook(scope: WebhookScope) {
  return useWebhookMutation(scope, (id: number) => api.delete<void>(`${scope}/webhooks/${id}`));
}

/** Replaces the signing secret; the answer holds the new one, shown only once. */
export function useRotateWebhookSecret(scope: WebhookScope) {
  return useWebhookMutation(scope, (id: number) =>
    api.post<WebhookWithSecret>(`${scope}/webhooks/${id}/rotate-secret`),
  );
}

/** Sends a ping now and answers with the logged result. */
export function useTestWebhook(scope: WebhookScope) {
  return useWebhookMutation(scope, (id: number) =>
    api.post<WebhookDelivery>(`${scope}/webhooks/${id}/test`),
  );
}

export function useRedeliverWebhook(scope: WebhookScope) {
  return useWebhookMutation(scope, ({ id, deliveryId }: { id: number; deliveryId: number }) =>
    api.post<WebhookDelivery>(`${scope}/webhooks/${id}/deliveries/${deliveryId}/redeliver`),
  );
}
