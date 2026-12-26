import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import type { WebhookState } from "./webhooks";

/** The state of a webhook or a delivery as a badge. */
export function StateBadge({ state }: { state: WebhookState }) {
  return (
    <Badge
      variant={
        state.tone === "error" ? "destructive" : state.tone === "off" ? "outline" : "secondary"
      }
      className={cn(
        state.tone === "ok" && "text-green-700 dark:text-green-400",
        state.tone === "warning" && "text-amber-700 dark:text-amber-400",
      )}
    >
      {state.label}
    </Badge>
  );
}
