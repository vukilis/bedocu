import { LockIcon } from "lucide-react";
import { type ReactNode, useState } from "react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { useMe } from "@/lib/api/auth";
import type { LockInfo } from "@/lib/api/types";
import { type DateTimePrefs, formatDateTime } from "@/lib/datetime";

/**
 * Shown in the editor while another editor holds the note's lock: who, since
 * when, and a Take over button (with a confirmation when it is someone else).
 */
export function LockBanner({
  holder,
  lost,
  dirty,
  prefs,
  onTakeOver,
}: {
  holder: LockInfo;
  /** This editor had the lock and it was taken over. */
  lost: boolean;
  /** Unsaved changes in this editor. */
  dirty: boolean;
  prefs: DateTimePrefs | undefined;
  onTakeOver: () => Promise<void>;
}) {
  const me = useMe().data;
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const self = me?.id === holder.user.id;
  const name = <strong className="font-semibold">{self ? "You" : holder.user.username}</strong>;
  const since = formatDateTime(holder.since, prefs);

  const takeOver = async () => {
    setBusy(true);
    try {
      await onTakeOver();
    } finally {
      setBusy(false);
    }
  };

  let text: ReactNode;
  if (lost) {
    text = (
      <>
        {self ? (
          "You opened this note in another tab or window, which took over editing."
        ) : (
          <>
            {name} took over editing at {since}.
          </>
        )}{" "}
        {dirty
          ? "Your unsaved changes are kept here: take over again to save them."
          : "Editing is off here."}
      </>
    );
  } else if (self) {
    text = "You are editing this note in another tab or window. Editing is off here.";
  } else {
    text = (
      <>
        {name} is editing this note (since {since}). Editing is off until they finish; this page
        follows their saves.
      </>
    );
  }

  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b bg-amber-50 px-3 py-2 text-sm md:px-4 dark:bg-amber-950/40"
    >
      <LockIcon className="size-4 shrink-0 text-amber-600" aria-hidden="true" />
      <p className="min-w-0 flex-1">{text}</p>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={busy}
        onClick={() => (self ? void takeOver() : setConfirm(true))}
      >
        {self ? "Edit here" : "Take over"}
      </Button>
      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Take over editing?</AlertDialogTitle>
            <AlertDialogDescription>
              {holder.user.username} can't save this note any more until they take it back. Changes
              they have not saved yet stay in their editor.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void takeOver()}>Take over</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
