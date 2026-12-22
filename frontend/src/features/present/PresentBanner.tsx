import { RadioIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useMe } from "@/lib/api/auth";
import { usePresentation } from "@/lib/api/present";

/**
 * "<name> is presenting · Watch" above a note someone else presents live
 * (refreshed by presentation.started/ended events, polled while the event
 * stream is down).
 */
export function PresentBanner({ docId, onFollow }: { docId: number; onFollow: () => void }) {
  const p = usePresentation(docId).data;
  const me = useMe().data;
  if (!p || p.presenter.id === me?.id) return null;
  return (
    <p
      role="status"
      className="flex items-center gap-2 border-b bg-muted/40 px-3 py-1.5 text-sm md:px-4"
    >
      <RadioIcon className="size-4 shrink-0 text-red-500" aria-hidden="true" />
      <span className="min-w-0 truncate">{p.presenter.username} is presenting this note</span>
      <Button size="sm" variant="outline" className="ml-auto h-7" onClick={onFollow}>
        Watch
      </Button>
    </p>
  );
}
