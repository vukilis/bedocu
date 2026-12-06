import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { Document } from "@/lib/api/types";

/**
 * Shown when a save hits 409 version_conflict: someone else saved first.
 * The user keeps their version (overwrite), takes the server's, or copies
 * theirs to the clipboard before deciding.
 */
export function ConflictDialog({
  current,
  mine,
  onKeepMine,
  onTakeTheirs,
  onOpenChange,
}: {
  /** The server's document; null = dialog closed. */
  current: Document | null;
  mine: string;
  onKeepMine: () => void;
  onTakeTheirs: () => void;
  onOpenChange: (open: boolean) => void;
}) {
  async function copyMine() {
    try {
      await navigator.clipboard.writeText(mine);
      toast.success("Your version is on the clipboard.");
    } catch {
      toast.error("Could not access the clipboard.");
    }
  }

  return (
    <Dialog open={current !== null} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>This note changed while you were editing</DialogTitle>
          <DialogDescription>
            {current?.updated_by?.username ?? "Someone"} saved version {current?.version} on{" "}
            {current ? new Date(current.updated_at).toLocaleString() : ""}. Choose which version to
            keep.
          </DialogDescription>
        </DialogHeader>
        {current && (
          <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded-md border bg-muted/50 p-3 text-xs">
            {current.content || "(empty)"}
          </pre>
        )}
        <DialogFooter className="gap-2 sm:justify-between">
          <Button variant="ghost" onClick={copyMine}>
            Copy mine to clipboard
          </Button>
          <div className="flex gap-2">
            <Button variant="outline" onClick={onTakeTheirs}>
              Take theirs
            </Button>
            <Button onClick={onKeepMine}>Keep mine</Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
