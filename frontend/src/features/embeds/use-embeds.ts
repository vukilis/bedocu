import { useMemo } from "react";
import { useClientConfig } from "@/lib/api/config";
import { usePreferences } from "@/lib/api/preferences";
import type { EmbedSettings } from "./host";

const NONE: readonly string[] = [];

/** The embeds prop of Preview for a signed-in user: the providers that are on and the embeds_autoload preference. */
export function useEmbeds(): EmbedSettings {
  const enabled = useClientConfig().data?.embeds ?? NONE;
  const autoload = usePreferences().data?.embeds_autoload ?? false;
  return useMemo(() => ({ enabled, autoload }), [enabled, autoload]);
}
