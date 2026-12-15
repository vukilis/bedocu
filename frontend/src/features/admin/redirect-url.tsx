import { CopyIcon } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";

async function copyRedirectUrl(url: string) {
  try {
    await navigator.clipboard.writeText(url);
    toast.success("Redirect URL copied", { description: url });
  } catch {
    toast.error("Could not access the clipboard.", { description: url });
  }
}

/** The redirect URL to register at the provider, with a copy button. */
export function RedirectUrl({ url }: { url: string }) {
  return (
    <div className="flex items-center gap-2">
      <code className="min-w-0 flex-1 break-all rounded-md bg-muted px-2 py-1 text-xs">{url}</code>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="size-7"
        onClick={() => copyRedirectUrl(url)}
        aria-label="Copy redirect URL"
        title="Copy redirect URL"
      >
        <CopyIcon aria-hidden />
      </Button>
    </div>
  );
}
