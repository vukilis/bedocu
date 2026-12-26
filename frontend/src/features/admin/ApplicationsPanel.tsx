import { InstanceWebhooksCard } from "./InstanceWebhooksCard";
import { OAuthAppsCard } from "./OAuthAppsCard";

/** Admin → Applications: OAuth apps and instance-wide webhooks (v9.0.0). */
export function ApplicationsPanel() {
  return (
    <>
      <OAuthAppsCard />
      <InstanceWebhooksCard />
    </>
  );
}
