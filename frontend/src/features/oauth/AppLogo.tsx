// Also on the consent page, a cold route: icons by subpath only.
import AppWindowIcon from "lucide-react/icons/app-window";
import { useState } from "react";

/** An OAuth app's logo, or a plain icon without one. The name is next to it. */
export function AppLogo({
  url,
  className = "size-10",
}: {
  url: string | null;
  className?: string;
}) {
  const [failed, setFailed] = useState<string | null>(null);
  return (
    <span
      aria-hidden="true"
      className={`flex shrink-0 items-center justify-center overflow-hidden rounded-md border bg-muted/40 ${className}`}
    >
      {url && failed !== url ? (
        <img src={url} alt="" className="size-full object-contain" onError={() => setFailed(url)} />
      ) : (
        <AppWindowIcon className="size-1/2 text-muted-foreground" />
      )}
    </span>
  );
}
