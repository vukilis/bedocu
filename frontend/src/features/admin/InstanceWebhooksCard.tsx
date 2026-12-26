import { WebhooksCard } from "@/features/webhooks/WebhooksCard";

/** Admin → Applications: webhooks for the whole instance. */
export function InstanceWebhooksCard() {
  return (
    <WebhooksCard
      scope="admin"
      title="Instance-wide webhooks"
      description="They get the events of every project, whoever owns it. Users add webhooks for what they can see in Settings → Webhooks."
    />
  );
}
