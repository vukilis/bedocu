import { useBlocker } from "@tanstack/react-router";
import { useRef } from "react";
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

/**
 * Asks before an in-app navigation (sidebar, links, back button) leaves the
 * editor with changes nothing will save. shouldBlock gets the next and the
 * current pathname and is read at navigation time, so it may use refs.
 * Reload and tab close are covered separately (beforeunload).
 */
export function LeaveGuard({
  shouldBlock,
}: {
  shouldBlock: (next: string, current: string) => boolean;
}) {
  const block = useRef(shouldBlock);
  block.current = shouldBlock;
  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => block.current(next.pathname, current.pathname),
    enableBeforeUnload: false,
    withResolver: true,
  });
  const open = blocker.status === "blocked";

  return (
    <AlertDialog open={open} onOpenChange={(o) => !o && blocker.reset?.()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Discard unsaved changes?</AlertDialogTitle>
          <AlertDialogDescription>
            You are leaving the editor. Changes not saved yet are lost.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Keep editing</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={() => blocker.proceed?.()}>
            Discard
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
