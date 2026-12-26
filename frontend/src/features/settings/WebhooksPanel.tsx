import { WebhooksCard } from "@/features/webhooks/WebhooksCard";

/** Settings → Developer → Webhooks: the user's own ones. */
export function WebhooksPanel() {
  return (
    <WebhooksCard
      scope="me"
      title="Webhooks"
      description="Tell other apps when something changes: bedocu sends them a signed request. You only get events from projects you can see."
    />
  );
}
