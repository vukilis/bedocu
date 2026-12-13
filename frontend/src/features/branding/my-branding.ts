// The logged-in user's branding (v4.0.0, "Personal branding"): name,
// description and logo from their preferences (the user's values, else the
// built-in ones), falling back to what this browser cached last so the first
// render doesn't flash the defaults. Logged-out pages use the built-in brand.
import { useState } from "react";
import { DEFAULT_BRAND_NAME, readCachedAppearance } from "@/features/theme/appearance";
import { usePreferences } from "@/lib/api/preferences";
import type { Brand } from "./branding";

export function useMyBranding(): Brand {
  const prefs = usePreferences().data;
  const [cached] = useState(readCachedAppearance);
  if (prefs) {
    return {
      name: prefs.brand_name.trim() || DEFAULT_BRAND_NAME,
      description: prefs.brand_description,
      logoUrl: prefs.brand_logo_url ?? null,
    };
  }
  return { name: cached.name, description: "", logoUrl: cached.logoUrl };
}
