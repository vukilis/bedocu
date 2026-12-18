// Branding in the UI: the user's own logo and name (personal branding,
// v4.0.0) inside the app, the built-in logo and name on the logged-out pages
// (login, public share page). Used by cold routes: keep the imports light.
import { useEffect, useState } from "react";
import { Logo } from "@/components/logo";
import { DEFAULT_BRAND_NAME, documentTitle } from "@/features/theme/appearance";
import { cn } from "@/lib/utils";

export interface Brand {
  name: string;
  description: string;
  /** null = the built-in logo. */
  logoUrl: string | null;
}

/** An uploaded logo, or the built-in bedocu mark (null, or the image failed to load). */
export function BrandLogo({ className, logoUrl }: { className?: string; logoUrl: string | null }) {
  const [failed, setFailed] = useState<string | null>(null);
  if (!logoUrl || failed === logoUrl) return <Logo className={className} />;
  return (
    <img
      src={logoUrl}
      alt=""
      aria-hidden="true"
      className={cn("size-6 shrink-0 rounded-md object-contain", className)}
      onError={() => setFailed(logoUrl)}
    />
  );
}

/** Logged-out pages: sets the tab title to "<page> · BeDocu" (or "BeDocu"). */
export function useDocumentTitle(page?: string) {
  useTabTitle(DEFAULT_BRAND_NAME, page);
}

/** Sets the browser tab title to "<page> · <name>" (or the name). */
export function useTabTitle(name: string, page?: string) {
  useEffect(() => {
    document.title = documentTitle(name, page);
  }, [name, page]);
}
