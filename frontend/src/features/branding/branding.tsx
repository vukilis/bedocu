// Workspace branding in the UI (v4.0.0): name, description and logo from
// GET /branding (works without a session), falling back to what this browser
// cached last so the first render doesn't flash the defaults. Used by cold
// routes (login, public share page): keep the imports light.
import { useEffect, useState } from "react";
import { Logo } from "@/components/logo";
import { documentTitle, readCachedAppearance } from "@/features/theme/appearance";
import { useBranding } from "@/lib/api/workspace";
import { cn } from "@/lib/utils";

export interface WorkspaceBranding {
  name: string;
  description: string;
  /** null = the built-in logo. */
  logoUrl: string | null;
}

export function useWorkspaceBranding(): WorkspaceBranding {
  const data = useBranding().data;
  const [cached] = useState(readCachedAppearance);
  if (data) {
    return {
      name: data.name.trim() || cached.name,
      description: data.description,
      logoUrl: data.logo_url,
    };
  }
  // A personal logo (cached while logged in) is not served without a session.
  const logoUrl = cached.logoUrl?.startsWith("/api/v1/me/") ? null : cached.logoUrl;
  return { name: cached.name, description: "", logoUrl };
}

/** The workspace logo (uploaded image) or the built-in bedocu mark. */
export function WorkspaceLogo({
  className,
  logoUrl,
}: {
  className?: string;
  /** Pass when the caller already has it; else read from the branding. */
  logoUrl?: string | null;
}) {
  const fromBranding = useWorkspaceBranding().logoUrl;
  const url = logoUrl === undefined ? fromBranding : logoUrl;
  const [failed, setFailed] = useState<string | null>(null);
  if (!url || failed === url) return <Logo className={className} />;
  return (
    <img
      src={url}
      alt=""
      aria-hidden="true"
      className={cn("size-6 shrink-0 rounded-md object-contain", className)}
      onError={() => setFailed(url)}
    />
  );
}

/** Sets the browser tab title to "<page> · <workspace>" (or the workspace name). */
export function useDocumentTitle(page?: string) {
  useTabTitle(useWorkspaceBranding().name, page);
}

/** Sets the browser tab title to "<page> · <name>" (or the name). */
export function useTabTitle(name: string, page?: string) {
  useEffect(() => {
    document.title = documentTitle(name, page);
  }, [name, page]);
}
