// Per-icon imports, not the "lucide-react" barrel: the toaster is part of the
// entry chunk, and build/chunks.ts sees through these which icons it needs
// (the rest go to the lazy "icons" chunk).
import CircleCheckIcon from "lucide-react/icons/circle-check";
import InfoIcon from "lucide-react/icons/info";
import Loader2Icon from "lucide-react/icons/loader-circle";
import OctagonXIcon from "lucide-react/icons/octagon-x";
import TriangleAlertIcon from "lucide-react/icons/triangle-alert";
import { Toaster as Sonner, type ToasterProps } from "sonner";
import { useTheme } from "@/features/theme/theme-provider";

const Toaster = ({ ...props }: ToasterProps) => {
  // bedocu's own theme provider (not next-themes): follow what is actually shown.
  const { resolvedTheme } = useTheme();

  return (
    <Sonner
      theme={resolvedTheme}
      className="toaster group"
      icons={{
        success: <CircleCheckIcon className="size-4" />,
        info: <InfoIcon className="size-4" />,
        warning: <TriangleAlertIcon className="size-4" />,
        error: <OctagonXIcon className="size-4" />,
        loading: <Loader2Icon className="size-4 animate-spin" />,
      }}
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
          "--border-radius": "var(--radius)",
        } as React.CSSProperties
      }
      {...props}
    />
  );
};

export { Toaster };
