// The logged-in user's branding (v4.0.0, "Personal branding"): name,
// description and logo from their preferences (the user's values, else the
// workspace's), falling back to what this browser cached last so the first
// render doesn't flash the defaults. Logged-out pages use useWorkspaceBranding.
import { useState } from "react";
import { DEFAULT_WORKSPACE_NAME, readCachedAppearance } from "@/features/theme/appearance";
import { usePreferences } from "@/lib/api/preferences";
import type { WorkspaceBranding } from "./branding";

export function useMyBranding(): WorkspaceBranding {
  const prefs = usePreferences().data;
  const [cached] = useState(readCachedAppearance);
  if (prefs) {
    return {
      name: prefs.brand_name.trim() || DEFAULT_WORKSPACE_NAME,
      description: prefs.brand_description,
      logoUrl: prefs.brand_logo_url ?? null,
    };
  }
  return { name: cached.name, description: "", logoUrl: cached.logoUrl };
}
