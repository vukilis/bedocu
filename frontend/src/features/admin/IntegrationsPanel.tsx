import { RotateCcwIcon } from "lucide-react";
import { useId } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { EMBED_HELP } from "@/features/embeds/help";
import { useAdminEmbeds, useSwitchEmbed } from "@/lib/api/embeds";
import { apiErrorMessage } from "@/lib/api/errors";
import { usePreferences } from "@/lib/api/preferences";
import type { EmbedProvider, Preferences } from "@/lib/api/types";
import { formatDateTime } from "@/lib/datetime";

/** Admin → Integrations: embed providers and their switches (v9.0.0). */
export function IntegrationsPanel() {
  const embeds = useAdminEmbeds();
  const prefs = usePreferences().data;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Embeds</CardTitle>
        <CardDescription>
          Notes can show videos and documents from the sites you turn on here: put the page's
          address on a line of its own. Nothing is sent to a site until the reader presses Load or
          has chosen automatic loading in their preferences; from then on it sees them like any
          visitor.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {embeds.isPending ? (
          <Skeleton className="h-64" />
        ) : embeds.isError ? (
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(embeds.error, "Could not load the embed providers.")}
          </p>
        ) : (
          <ul className="flex flex-col divide-y rounded-lg border">
            {embeds.data.map((p) => (
              <ProviderRow key={p.id} provider={p} prefs={prefs} />
            ))}
          </ul>
        )}
        <p className="text-muted-foreground text-xs">
          Pages that are already open follow after a reload. The defaults come from{" "}
          <code>BEDOCU_EMBEDS</code> in <code>.env</code>; a switch changed here wins over them and
          stays after a restart.
        </p>
      </CardContent>
    </Card>
  );
}

/** Where the provider's state comes from. */
function origin(p: EmbedProvider, prefs: Preferences | undefined): string {
  const env = `${p.from_env ? "on" : "off"} in .env`;
  if (!p.overridden) return p.from_env ? "On in .env" : "Not turned on in .env";
  const by = p.updated_by ? ` by ${p.updated_by.username}` : "";
  const at = p.updated_at ? ` · ${formatDateTime(p.updated_at, prefs)}` : "";
  return `Turned ${p.enabled ? "on" : "off"} here${by}${at} (${env})`;
}

function ProviderRow({ provider: p, prefs }: { provider: EmbedProvider; prefs?: Preferences }) {
  const id = useId();
  const change = useSwitchEmbed();
  const help = EMBED_HELP[p.id];
  const set = (enabled: boolean | null) =>
    change.mutate(
      { id: p.id, enabled },
      { onError: (e) => toast.error(apiErrorMessage(e, `Could not change ${p.label}.`)) },
    );
  return (
    <li className="flex items-start gap-3 px-3 py-3">
      <Switch
        id={id}
        className="mt-0.5"
        checked={p.enabled}
        disabled={change.isPending}
        onCheckedChange={set}
      />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <Label htmlFor={id}>{p.label}</Label>
        {help && (
          <p className="text-sm">
            {help.what}. <span className="text-muted-foreground">{help.sharing}</span>
          </p>
        )}
        {help && <code className="break-all text-muted-foreground text-xs">{help.example}</code>}
        <div className="flex flex-wrap items-center gap-x-2 text-muted-foreground text-xs">
          <span>{origin(p, prefs)}</span>
          {p.overridden && (
            <Button
              variant="ghost"
              size="sm"
              className="h-6 px-2 text-xs"
              disabled={change.isPending}
              aria-label={`Reset ${p.label} to .env`}
              onClick={() => set(null)}
            >
              <RotateCcwIcon className="size-3.5" /> Reset
            </Button>
          )}
        </div>
      </div>
    </li>
  );
}
